package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
	"ip_checker/pkg/db"
	"ip_checker/pkg/models"
	"ip_checker/pkg/update"
	"ip_checker/pkg/version"
)

var agentVersion = version.Version

const (
	methodologyVersion = "methodology-v2"
	runConfigSchema    = "1"
)

type agentConfig struct {
	Server struct {
		URL string `yaml:"url"`
	} `yaml:"server"`
	Agent struct {
		Name                string   `yaml:"name"`
		EnrollmentTokenFile string   `yaml:"enrollment_token_file"`
		StateFile           string   `yaml:"state_file"`
		HeartbeatInterval   string   `yaml:"heartbeat_interval"`
		NetworkPollInterval string   `yaml:"network_poll_interval"`
		AllowInsecureHTTP   bool     `yaml:"allow_insecure_http"`
		JobPollInterval     string   `yaml:"job_poll_interval"`
		CheckerBinary       string   `yaml:"checker_binary"`
		SpoolDir            string   `yaml:"spool_dir"`
		ControlEndpoints    []string `yaml:"control_endpoints"`
	} `yaml:"agent"`
}

type agentState struct {
	AgentID             string    `json:"agent_id,omitempty"`
	AgentToken          string    `json:"agent_token"`
	EnrollmentRequestID string    `json:"enrollment_request_id,omitempty"`
	PendingEnrollment   bool      `json:"pending_enrollment,omitempty"`
	Name                string    `json:"name,omitempty"`
	CreatedAt           time.Time `json:"created_at,omitempty"`
}

type agentRuntime struct {
	cfg      agentConfig
	state    agentState
	client   *httpClient
	metadata models.AgentMetadata

	networkMu sync.RWMutex
	network   *models.NetworkObservation

	controlMu     sync.RWMutex
	controlReport *models.ControlCheckReport
}

// A narrow wrapper keeps request timeout policy in one place.
type httpClient struct {
	client *http.Client
	base   string
}

func main() {
	configPath := flag.String("config", "agent.yaml", "Path to agent YAML configuration")
	updateNow := flag.Bool("update", false, "Update this agent to the latest stable release")
	showVersion := flag.Bool("version", false, "Print agent version")
	flag.Parse()
	if *showVersion {
		fmt.Println(agentVersion)
		return
	}

	if *updateNow && *configPath == "agent.yaml" {
		if _, err := os.Stat(*configPath); err != nil {
			if _, fallbackErr := os.Stat("/etc/checkrkntools-agent/agent.yaml"); fallbackErr == nil {
				*configPath = "/etc/checkrkntools-agent/agent.yaml"
			}
		}
	}
	cfg, err := loadAgentConfig(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	if *updateNow {
		if _, err := loadAgentState(cfg.Agent.StateFile); err != nil {
			log.Fatalf("refusing update without a valid existing agent identity: %v", err)
		}
		executable, err := os.Executable()
		if err != nil {
			log.Fatal(err)
		}
		checker := cfg.Agent.CheckerBinary
		if !filepath.IsAbs(checker) {
			checker = filepath.Join(filepath.Dir(executable), checker)
		}
		updateCtx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		if err := update.Run(updateCtx, update.Options{
			Component: "agent", Installed: agentVersion, Service: "checkrkn-agent.service", ConfigPath: *configPath,
			Binaries: []update.Binary{{AssetName: "checkrkn-agent", Path: executable}, {AssetName: "ip_checker", Path: checker}},
			Preserve: []string{cfg.Agent.StateFile, cfg.Agent.EnrollmentTokenFile}, RequireHeartbeat: true,
		}); err != nil {
			log.Fatal(err)
		}
		return
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	runtimeAgent, err := newAgentRuntime(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("agent %s (%s) started; heartbeat=%s network_poll=%s",
		runtimeAgent.state.Name, runtimeAgent.state.AgentID,
		runtimeAgent.heartbeatInterval(), runtimeAgent.networkInterval())
	if err := runtimeAgent.run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func loadAgentConfig(path string) (agentConfig, error) {
	var cfg agentConfig
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("read agent config %q: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("parse agent config: %w", err)
	}
	cfg.Server.URL = strings.TrimRight(strings.TrimSpace(os.ExpandEnv(cfg.Server.URL)), "/")
	if cfg.Server.URL == "" {
		return cfg, errors.New("server.url is required")
	}
	parsed, err := url.Parse(cfg.Server.URL)
	if err != nil || parsed.Host == "" {
		return cfg, errors.New("server.url must be an absolute URL")
	}
	if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return cfg, errors.New("server.url must be an origin without path, query, or fragment")
	}
	if parsed.Scheme != "https" && !(cfg.Agent.AllowInsecureHTTP && parsed.Scheme == "http") {
		return cfg, errors.New("server.url must use HTTPS; HTTP is allowed only with agent.allow_insecure_http=true for isolated testing")
	}
	if cfg.Agent.StateFile == "" {
		cfg.Agent.StateFile = "/var/lib/checkrkntools-agent/state.json"
	}
	if cfg.Agent.EnrollmentTokenFile == "" {
		cfg.Agent.EnrollmentTokenFile = "/var/lib/checkrkntools-agent/enrollment.token"
	}
	if cfg.Agent.HeartbeatInterval == "" {
		cfg.Agent.HeartbeatInterval = "5m"
	}
	if cfg.Agent.NetworkPollInterval == "" {
		cfg.Agent.NetworkPollInterval = "15m"
	}
	if cfg.Agent.JobPollInterval == "" {
		cfg.Agent.JobPollInterval = "30s"
	}
	if cfg.Agent.CheckerBinary == "" {
		cfg.Agent.CheckerBinary = "ip_checker"
	}
	if cfg.Agent.SpoolDir == "" {
		cfg.Agent.SpoolDir = filepath.Join(filepath.Dir(cfg.Agent.StateFile), "spool")
	}
	if len(cfg.Agent.ControlEndpoints) == 0 {
		cfg.Agent.ControlEndpoints = []string{"www.cloudflare.com", "www.google.com", "www.microsoft.com"}
	}
	if len(cfg.Agent.ControlEndpoints) > 5 {
		return cfg, errors.New("agent.control_endpoints must contain at most 5 hostnames")
	}
	for i, endpoint := range cfg.Agent.ControlEndpoints {
		endpoint = strings.ToLower(strings.TrimSpace(endpoint))
		if !validControlHostname(endpoint) {
			return cfg, fmt.Errorf("agent.control_endpoints[%d] must be a DNS hostname without scheme, path or port", i)
		}
		cfg.Agent.ControlEndpoints[i] = endpoint
	}
	heartbeatInterval, err := time.ParseDuration(cfg.Agent.HeartbeatInterval)
	if err != nil || heartbeatInterval <= 0 {
		return cfg, fmt.Errorf("agent.heartbeat_interval must be a positive duration")
	}
	networkInterval, err := time.ParseDuration(cfg.Agent.NetworkPollInterval)
	if err != nil || networkInterval <= 0 {
		return cfg, fmt.Errorf("agent.network_poll_interval must be a positive duration")
	}
	jobPollInterval, err := time.ParseDuration(cfg.Agent.JobPollInterval)
	if err != nil || jobPollInterval < 5*time.Second || jobPollInterval > 10*time.Minute {
		return cfg, fmt.Errorf("agent.job_poll_interval must be between 5s and 10m")
	}
	return cfg, nil
}

func newAgentRuntime(ctx context.Context, cfg agentConfig) (*agentRuntime, error) {
	state, err := loadAgentState(cfg.Agent.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		state.AgentToken, err = generateAgentToken()
		if err != nil {
			return nil, err
		}
		state.EnrollmentRequestID, err = generateUUID()
		if err != nil {
			return nil, err
		}
		state.PendingEnrollment = true
		if err := saveAgentState(cfg.Agent.StateFile, state); err != nil {
			return nil, fmt.Errorf("persist provisional agent identity: %w", err)
		}
	} else if err != nil {
		return nil, err
	}

	if state.PendingEnrollment || state.AgentID == "" {
		state, err = enroll(ctx, cfg, state)
		if err != nil {
			return nil, err
		}
		if err := saveAgentState(cfg.Agent.StateFile, state); err != nil {
			return nil, fmt.Errorf("save enrolled agent state: %w", err)
		}
		if err := os.Remove(cfg.Agent.EnrollmentTokenFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("warning: enrolled successfully but could not remove enrollment token file: %v", err)
		}
		log.Printf("agent enrolled: %s (%s)", state.Name, state.AgentID)
	}
	if state.AgentID == "" || state.AgentToken == "" {
		return nil, errors.New("agent state is incomplete")
	}

	hostname, _ := os.Hostname()
	name := strings.TrimSpace(cfg.Agent.Name)
	if name == "" {
		name = hostname
	}
	metadata := models.AgentMetadata{
		Name: name, Host: hostname, OS: runtime.GOOS, Arch: runtime.GOARCH, Version: agentVersion,
		Capabilities: models.SupportedProbeKinds(),
	}
	return &agentRuntime{
		cfg:   cfg,
		state: state,
		client: &httpClient{
			client: &http.Client{Timeout: 2 * time.Minute},
			base:   cfg.Server.URL,
		},
		metadata: metadata,
	}, nil
}

func enroll(ctx context.Context, cfg agentConfig, state agentState) (agentState, error) {
	info, err := os.Stat(cfg.Agent.EnrollmentTokenFile)
	if err != nil {
		return state, fmt.Errorf("enrollment token file: %w", err)
	}
	if info.Mode().Perm()&0077 != 0 {
		return state, fmt.Errorf("enrollment token file %q must have permissions 0600", cfg.Agent.EnrollmentTokenFile)
	}
	tokenBytes, err := os.ReadFile(cfg.Agent.EnrollmentTokenFile)
	if err != nil {
		return state, fmt.Errorf("read enrollment token: %w", err)
	}
	enrollmentToken := strings.TrimSpace(string(tokenBytes))
	if enrollmentToken == "" {
		return state, errors.New("enrollment token file is empty")
	}

	hostname, _ := os.Hostname()
	request := models.AgentEnrollmentRequest{
		EnrollmentToken: enrollmentToken,
		RequestID:       state.EnrollmentRequestID,
		AgentToken:      state.AgentToken,
		Metadata: models.AgentMetadata{
			Name: cfg.Agent.Name, Host: hostname,
			OS: runtime.GOOS, Arch: runtime.GOARCH, Version: agentVersion,
		},
	}
	var response models.AgentEnrollmentResponse
	if err := postJSON(ctx, &http.Client{Timeout: 20 * time.Second}, cfg.Server.URL+"/api/v1/agents/enroll", "", request, &response); err != nil {
		return state, fmt.Errorf("agent enrollment failed (safe to retry with the same state and enrollment token): %w", err)
	}
	if response.AgentID == "" || response.Name == "" {
		return state, errors.New("server returned incomplete agent enrollment response")
	}
	state.AgentID = response.AgentID
	state.Name = response.Name
	state.CreatedAt = response.CreatedAt
	state.PendingEnrollment = false
	return state, nil
}

func generateAgentToken() (string, error) {
	var randomBytes [32]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		return "", fmt.Errorf("generate agent token: %w", err)
	}
	return "agt_" + base64.RawURLEncoding.EncodeToString(randomBytes[:]), nil
}

func generateUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate enrollment request ID: %w", err)
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:]), nil
}

func loadAgentState(path string) (agentState, error) {
	var state agentState
	info, err := os.Stat(path)
	if err != nil {
		return state, err
	}
	if info.Mode().Perm()&0077 != 0 {
		return state, fmt.Errorf("agent state file %q must have permissions 0600", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("parse agent state: %w", err)
	}
	if state.AgentToken == "" {
		return state, errors.New("agent state file does not contain an agent token")
	}
	if state.AgentID == "" && (!state.PendingEnrollment || state.EnrollmentRequestID == "") {
		return state, errors.New("agent state file is neither enrolled nor safely pending enrollment")
	}
	return state, nil
}

func saveAgentState(path string, state agentState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agent-state-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func (a *agentRuntime) heartbeatInterval() time.Duration {
	d, _ := time.ParseDuration(a.cfg.Agent.HeartbeatInterval)
	return d
}

func (a *agentRuntime) networkInterval() time.Duration {
	d, _ := time.ParseDuration(a.cfg.Agent.NetworkPollInterval)
	return d
}

func (a *agentRuntime) run(ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		a.runHeartbeatLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		a.runJobLoop(ctx)
	}()
	<-ctx.Done()
	wg.Wait()
	return ctx.Err()
}

func (a *agentRuntime) runHeartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(a.heartbeatInterval())
	defer ticker.Stop()
	networkDue := time.Time{}
	for {
		var network *models.NetworkObservation
		var controlCheck *models.ControlCheckReport
		if networkDue.IsZero() || !time.Now().Before(networkDue) {
			network = a.discoverNetwork(ctx)
			controlCheck = runControlChecks(ctx, a.cfg.Agent.ControlEndpoints)
			a.setControlCheck(controlCheck)
			networkDue = time.Now().Add(a.networkInterval())
		}
		if err := a.sendHeartbeatWithControl(ctx, network, controlCheck); err != nil {
			if !errors.Is(err, context.Canceled) {
				log.Printf("heartbeat failed: %v", err)
			}
		} else {
			log.Printf("heartbeat acknowledged by server")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *agentRuntime) setControlCheck(report *models.ControlCheckReport) {
	if report == nil {
		return
	}
	snapshot := *report
	snapshot.Observations = append([]models.ControlObservation(nil), report.Observations...)
	a.controlMu.Lock()
	a.controlReport = &snapshot
	a.controlMu.Unlock()
}

func (a *agentRuntime) currentControlCheck() *models.ControlCheckReport {
	a.controlMu.RLock()
	defer a.controlMu.RUnlock()
	if a.controlReport == nil {
		return nil
	}
	snapshot := *a.controlReport
	snapshot.Observations = append([]models.ControlObservation(nil), a.controlReport.Observations...)
	return &snapshot
}

func (a *agentRuntime) discoverNetwork(ctx context.Context) *models.NetworkObservation {
	info, err := db.GetSourceInfo(ctx)
	if err != nil {
		log.Printf("network discovery failed: %v", err)
		return nil
	}
	observation := &models.NetworkObservation{
		ASN: info.ASN, ASNOrg: info.ASNOrg,
		ProviderLabel: info.ProviderLabel, Source: "ipinfo.io",
		ObservedAt: time.Now().UTC(),
	}
	ip := net.ParseIP(info.IP)
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		log.Printf("network discovery returned a non-public IP; observation omitted")
		return nil
	}
	if ip.To4() != nil {
		observation.PublicIPv4 = ip.String()
	} else {
		observation.PublicIPv6 = ip.String()
	}
	a.networkMu.Lock()
	a.network = observation
	a.networkMu.Unlock()
	return observation
}

func (a *agentRuntime) currentNetworkSnapshot() *models.NetworkObservation {
	a.networkMu.RLock()
	defer a.networkMu.RUnlock()
	if a.network == nil {
		return nil
	}
	snapshot := *a.network
	return &snapshot
}

func (a *agentRuntime) sendHeartbeat(ctx context.Context, network *models.NetworkObservation) error {
	return a.sendHeartbeatWithControl(ctx, network, nil)
}

func (a *agentRuntime) sendHeartbeatWithControl(ctx context.Context, network *models.NetworkObservation, control *models.ControlCheckReport) error {
	request := models.AgentHeartbeat{Metadata: a.metadata, Network: network, ControlCheck: control}
	var response models.AgentHeartbeatResponse
	return postJSON(ctx, a.client.client, a.client.base+"/api/v1/agents/heartbeat", a.state.AgentToken, request, &response)
}

func postJSON(ctx context.Context, client *http.Client, endpoint, bearer string, payload, response any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &httpStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(message))}
	}
	if response == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(response); err != nil {
		return fmt.Errorf("decode server response: %w", err)
	}
	return nil
}

func validControlHostname(hostname string) bool {
	if hostname == "" || len(hostname) > 253 || net.ParseIP(hostname) != nil ||
		strings.ContainsAny(hostname, "/:@[] \t\r\n") {
		return false
	}
	for _, label := range strings.Split(hostname, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}
