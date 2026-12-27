package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
	"ip_checker/pkg/allowlist"
	"ip_checker/pkg/db"
	"ip_checker/pkg/models"
	"ip_checker/pkg/update"
	"ip_checker/pkg/version"
)

const defaultConfigPath = "config.yaml"

const maxRequestBody = 32 << 20

type serverConfig struct {
	Database struct {
		URL string `yaml:"url"`
	} `yaml:"database"`
	Server struct {
		ListenAddr  string `yaml:"listen_addr"`
		PublicURL   string `yaml:"public_url"`
		MetricsAddr string `yaml:"metrics_listen_addr"`
	} `yaml:"server"`
	Scheduler struct {
		Enabled          bool     `yaml:"enabled"`
		TargetFile       string   `yaml:"target_file"`
		TargetList       string   `yaml:"target_list"`
		TimesUTC         []string `yaml:"times_utc"`
		Profile          string   `yaml:"profile"`
		Ports            []int    `yaml:"ports"`
		Domain           string   `yaml:"domain"`
		ControlDomain    string   `yaml:"control_domain"`
		SpeedURL         string   `yaml:"speed_url"`
		SpeedControlURL  string   `yaml:"speed_control_url"`
		Timeout          string   `yaml:"timeout"`
		Workers          int      `yaml:"workers"`
		ThrottleSamples  int      `yaml:"throttle_samples"`
		ThrottleInterval string   `yaml:"throttle_interval"`
		RunTimeout       string   `yaml:"run_timeout"`
		Kind             string   `yaml:"kind"`
		DNSQueryName     string   `yaml:"dns_query_name"`
		DNSQueryType     string   `yaml:"dns_query_type"`
		DNSResolver      string   `yaml:"dns_resolver"`
		DNSTCP           bool     `yaml:"dns_tcp"`
	} `yaml:"job_scheduler"`
	DatasetRefresh struct {
		Enabled  bool     `yaml:"enabled"`
		Interval string   `yaml:"interval"`
		Sources  []string `yaml:"sources"`
	} `yaml:"dataset_refresh"`
}

type registryStore interface {
	Ping(context.Context) error
	RedeemEnrollmentToken(context.Context, string, string, string, models.AgentMetadata) (*db.AgentCredential, error)
	AuthenticateAgentToken(context.Context, string) (*db.AgentRecord, error)
	RecordAgentHeartbeat(context.Context, string, models.AgentHeartbeat) error
	SaveReport(*models.Report, *models.SourceInfo) error
	ClaimNextScanJob(context.Context, string) (*models.ScanJob, error)
	StartScanJob(context.Context, string, string, int) error
	CompleteScanJob(context.Context, string, string, int, *models.Report, *models.SourceInfo) (bool, error)
	FailScanJob(context.Context, string, string, int, string) error
	ActiveAllowlistRules(context.Context) ([]allowlist.Rule, error)
}

type api struct {
	store registryStore
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "enroll", "agents", "jobs", "analyze", "allowlist":
			if err := runAdminCommand(os.Args[1:]); err != nil {
				log.Fatal(err)
			}
			return
		}
	}
	if err := runServer(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func loadServerConfig(path string) (serverConfig, error) {
	var cfg serverConfig
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("read config %q: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %q: %w", path, err)
	}
	cfg.Database.URL = strings.TrimSpace(os.ExpandEnv(cfg.Database.URL))
	if cfg.Database.URL == "" {
		cfg.Database.URL = strings.TrimSpace(os.Getenv("DB_URL"))
	}
	if cfg.Database.URL == "" {
		return cfg, errors.New("database.url or DB_URL is required")
	}
	if cfg.Server.ListenAddr == "" {
		cfg.Server.ListenAddr = "127.0.0.1:8080"
	}
	if cfg.Scheduler.Enabled {
		cfg.Scheduler.TargetList = strings.TrimSpace(cfg.Scheduler.TargetList)
		cfg.Scheduler.TargetFile = strings.TrimSpace(cfg.Scheduler.TargetFile)
		if cfg.Scheduler.TargetList != "" && cfg.Scheduler.TargetFile != "" {
			return cfg, errors.New("job_scheduler.target_list and target_file are mutually exclusive")
		}
		if cfg.Scheduler.TargetList != "" && strings.EqualFold(cfg.Scheduler.Kind, models.ProbeKindDNS) {
			return cfg, errors.New("job_scheduler.target_list cannot be used with kind=dns")
		}
		if cfg.Scheduler.TargetList == "" && cfg.Scheduler.TargetFile == "" {
			cfg.Scheduler.TargetFile = "ips.txt"
		}
		if cfg.Scheduler.TargetFile != "" && !filepath.IsAbs(cfg.Scheduler.TargetFile) {
			cfg.Scheduler.TargetFile = filepath.Join(filepath.Dir(path), cfg.Scheduler.TargetFile)
		}
		if len(cfg.Scheduler.TimesUTC) == 0 {
			cfg.Scheduler.TimesUTC = []string{"04:00", "12:00", "20:00"}
		}
		if cfg.Scheduler.Profile == "" {
			cfg.Scheduler.Profile = "standard"
		}
		if len(cfg.Scheduler.Ports) == 0 {
			cfg.Scheduler.Ports = []int{443}
		}
		if cfg.Scheduler.Domain == "" {
			cfg.Scheduler.Domain = "youtube.com"
		}
		if cfg.Scheduler.Timeout == "" {
			cfg.Scheduler.Timeout = "3s"
		}
		if cfg.Scheduler.Workers == 0 {
			cfg.Scheduler.Workers = 20
		}
		if cfg.Scheduler.ThrottleSamples == 0 {
			cfg.Scheduler.ThrottleSamples = 5
		}
		if cfg.Scheduler.ThrottleInterval == "" {
			cfg.Scheduler.ThrottleInterval = "50ms"
		}
		if cfg.Scheduler.RunTimeout == "" {
			cfg.Scheduler.RunTimeout = "30m"
		}
		for _, clock := range cfg.Scheduler.TimesUTC {
			if _, err := time.Parse("15:04", clock); err != nil {
				return cfg, fmt.Errorf("scheduler.times_utc entry %q must use HH:MM", clock)
			}
		}
	}
	if cfg.DatasetRefresh.Enabled {
		if _, err := datasetRefreshInterval(cfg); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

// datasetRefreshInterval parses dataset_refresh.interval (Go duration,
// default 24h) for the refresh loop.
func datasetRefreshInterval(cfg serverConfig) (time.Duration, error) {
	raw := strings.TrimSpace(cfg.DatasetRefresh.Interval)
	if raw == "" {
		return 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("dataset_refresh.interval %q must be a positive duration (e.g. 24h)", raw)
	}
	return d, nil
}

func openStore(ctx context.Context, configPath string) (*db.TSDBStore, serverConfig, error) {
	cfg, err := loadServerConfig(configPath)
	if err != nil {
		return nil, cfg, err
	}
	store, err := db.NewTSDBStore(cfg.Database.URL)
	if err != nil {
		return nil, cfg, err
	}
	return store, cfg, nil
}

func runServer(args []string) error {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	configPath := fs.String("config", defaultConfigPath, "Path to config.yaml")
	updateNow := fs.Bool("update", false, "Update this server to the latest stable release")
	showVersion := fs.Bool("version", false, "Print server version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *showVersion {
		fmt.Println(version.Version)
		return nil
	}
	if *updateNow {
		if *configPath == defaultConfigPath {
			if _, err := os.Stat(*configPath); err != nil {
				if _, fallbackErr := os.Stat("/etc/checkrkntools/config.yaml"); fallbackErr == nil {
					*configPath = "/etc/checkrkntools/config.yaml"
				}
			}
		}
		cfg, err := loadServerConfig(*configPath)
		if err != nil {
			return fmt.Errorf("load server config for update: %w", err)
		}
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		updateCtx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		return update.Run(updateCtx, update.Options{
			Component: "server", Installed: version.Version, Service: "checkrkn-server.service",
			ConfigPath: *configPath, DatabaseURL: cfg.Database.URL,
			HealthURL: update.LocalHealthURL(cfg.Server.ListenAddr),
			Binaries:  []update.Binary{{AssetName: "checkrkn-server", Path: executable}},
		})
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	store, cfg, err := openStore(ctx, *configPath)
	if err != nil {
		return fmt.Errorf("initialize server: %w", err)
	}
	defer store.Close()

	app := &api{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", app.handleHealth)
	mux.HandleFunc("POST /api/v1/agents/enroll", app.handleEnroll)
	mux.HandleFunc("POST /api/v1/agents/heartbeat", app.handleHeartbeat)
	mux.HandleFunc("GET /api/v1/agents/jobs", app.handleJobs)
	mux.HandleFunc("GET /api/v1/agents/allowlist", app.handleAgentAllowlist)
	mux.HandleFunc("POST /api/v1/agents/jobs/{jobID}/start", app.handleJobStart)
	mux.HandleFunc("POST /api/v1/agents/jobs/{jobID}/complete", app.handleJobComplete)
	mux.HandleFunc("POST /api/v1/agents/jobs/{jobID}/fail", app.handleJobFail)
	mux.HandleFunc("POST /api/v1/report", app.handleReport)
	registerPublicDashboard(mux, app)

	httpServer := &http.Server{
		Addr:              cfg.Server.ListenAddr,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       3 * time.Minute,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	if cfg.Scheduler.Enabled {
		go runScheduler(ctx, store, cfg)
	}
	if cfg.DatasetRefresh.Enabled {
		go runDatasetRefresh(ctx, store, cfg)
	}

	if cfg.Server.MetricsAddr != "" {
		go serveMetrics(ctx, cfg.Server.MetricsAddr, store)
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("CheckRKNTools server listening on %s", cfg.Server.ListenAddr)
		if cfg.Server.PublicURL != "" {
			log.Printf("Public API URL: %s", strings.TrimRight(cfg.Server.PublicURL, "/"))
		}
		serverErr <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func runAdminCommand(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: checkrkn-server enroll create|agents list|agents revoke|jobs create|jobs list")
	}
	configPath := defaultConfigPath
	for i := 1; i < len(args); i++ {
		if (args[i] == "-config" || args[i] == "--config") && i+1 < len(args) {
			configPath = args[i+1]
			break
		}
		if strings.HasPrefix(args[i], "-config=") {
			configPath = strings.TrimPrefix(args[i], "-config=")
			break
		}
		if strings.HasPrefix(args[i], "--config=") {
			configPath = strings.TrimPrefix(args[i], "--config=")
			break
		}
	}
	store, _, err := openStore(context.Background(), configPath)
	if err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	defer store.Close()

	switch args[0] {
	case "enroll":
		if args[1] != "create" {
			return errors.New("usage: checkrkn-server enroll create --name NAME [--ttl 30m] [-config config.yaml]")
		}
		fs := flag.NewFlagSet("enroll create", flag.ContinueOnError)
		name := fs.String("name", "", "Agent name")
		ttlText := fs.String("ttl", "30m", "Token lifetime (5m..72h)")
		createdBy := fs.String("created-by", "local-admin", "Audit identity")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		ttl, err := time.ParseDuration(*ttlText)
		if err != nil {
			return fmt.Errorf("invalid --ttl: %w", err)
		}
		token, err := store.CreateEnrollmentToken(context.Background(), *name, *createdBy, ttl)
		if err != nil {
			return err
		}
		fmt.Printf("Agent name: %s\n", token.Name)
		fmt.Printf("Enrollment token (shown once):\n%s\n", token.Token)
		fmt.Printf("Expires at: %s\n", token.ExpiresAt.Format(time.RFC3339))
		return nil

	case "agents":
		switch args[1] {
		case "list":
			agents, err := store.ListAgents(context.Background())
			if err != nil {
				return err
			}
			if len(agents) == 0 {
				fmt.Println("No registered agents")
				return nil
			}
			fmt.Printf("%-36s %-18s %-9s %-20s %-18s %-8s %s\n", "ID", "NAME", "STATUS", "LAST SEEN (UTC)", "PUBLIC IPv4", "ASN", "PROVIDER")
			for _, a := range agents {
				lastSeen := "never"
				if a.LastSeenAt != nil {
					lastSeen = a.LastSeenAt.UTC().Format("2006-01-02 15:04:05")
				}
				asn := "-"
				if a.CurrentASN != nil {
					asn = fmt.Sprintf("AS%d", *a.CurrentASN)
				}
				fmt.Printf("%-36s %-18s %-9s %-20s %-18s %-8s %s\n", a.ID, a.Name, a.Status, lastSeen, a.CurrentPublicIPv4, asn, a.CurrentProvider)
			}
			return nil
		case "revoke":
			fs := flag.NewFlagSet("agents revoke", flag.ContinueOnError)
			agentID := fs.String("id", "", "Agent UUID")
			yes := fs.Bool("yes", false, "Do not ask for confirmation")
			_ = fs.String("config", configPath, "Path to config.yaml")
			if err := fs.Parse(args[2:]); err != nil {
				return err
			}
			if *agentID == "" {
				return errors.New("--id is required")
			}
			if !*yes {
				fmt.Printf("Revoke agent %s? Type 'yes' to continue: ", *agentID)
				var answer string
				if _, err := fmt.Scanln(&answer); err != nil {
					return err
				}
				if answer != "yes" {
					fmt.Println("Cancelled")
					return nil
				}
			}
			if err := store.RevokeAgent(context.Background(), *agentID); err != nil {
				return err
			}
			fmt.Println("Agent revoked")
			return nil
		default:
			return errors.New("usage: checkrkn-server agents list|revoke")
		}
	case "analyze":
		if len(args) > 1 && args[1] == "performance" {
			fs := flag.NewFlagSet("analyze performance", flag.ContinueOnError)
			days := fs.Int("days", 30, "Lookback window in days")
			limit := fs.Int("limit", 100, "Maximum number of profiles")
			if err := fs.Parse(args[2:]); err != nil {
				return err
			}
			if *days < 1 || *days > 365 {
				return errors.New("--days must be between 1 and 365")
			}
			if *limit < 1 || *limit > 500 {
				return errors.New("--limit must be between 1 and 500")
			}
			profiles, err := store.AgentPerformanceProfiles(
				context.Background(), time.Now().UTC().Add(-time.Duration(*days)*24*time.Hour), *limit,
			)
			if err != nil {
				return err
			}
			if len(profiles) == 0 {
				fmt.Println("No reliable methodology-v2 performance samples in the selected window")
				return nil
			}
			fmt.Printf("%-96s %8s %7s %14s %14s %-10s %s\n", "PROFILE", "SAMPLES", "AGENTS", "P50 TARGET/S", "P95 TARGET/S", "BASELINE", "LAST OBSERVED (UTC)")
			for _, profile := range profiles {
				baseline := "LOW_SAMPLE"
				if profile.SufficientSamples {
					baseline = "READY"
				}
				fmt.Printf("%-96s %8d %7d %14.3f %14.3f %-10s %s\n",
					profile.ProfileKey, profile.Samples, profile.Agents,
					profile.P50TargetsPerSec, profile.P95TargetsPerSec, baseline,
					profile.LastObservedAt.UTC().Format(time.RFC3339),
				)
			}
			return nil
		}
		rows, err := store.CompareVantages(context.Background(), 200)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			fmt.Println("No overlapping agent measurements in the last 24h")
			return nil
		}
		for _, row := range rows {
			agreement := "n/a"
			if row.ConclusiveVantages > 0 {
				agreement = fmt.Sprintf("%.1f%%", row.AgreementRate)
			}
			fmt.Printf(
				"%s:%d method=%s vantages=%d conclusive=%d agreement=%d/%s disagreement=%d indeterminate=%d quality_unknown=%d providers=%d asns=%d independence=%s profile=%s detail=%s\n",
				row.IP, row.Port, row.MethodologyVersion, row.Vantages, row.ConclusiveVantages,
				row.AgreementVantages, agreement, row.DisagreementVantages, row.IndeterminateVantages,
				row.QualityUnknownVantages, row.ProviderDiversity, row.ASNDiversity, row.IndependenceHint, row.MeasurementProfile, row.Detail,
			)
		}
		return nil
	case "jobs":
		return runJobsAdminCommand(store, args[1:], configPath)
	case "allowlist":
		return runAllowlistAdminCommand(store, args[1:], configPath)
	default:
		return errors.New("usage: checkrkn-server enroll create|agents list|agents revoke|jobs create|jobs list|allowlist add|list|remove|import-ips|versions|rollback|deactivate")
	}
}

func runJobsAdminCommand(store *db.TSDBStore, args []string, configPath string) error {
	if len(args) == 0 {
		return errors.New("usage: checkrkn-server jobs create|list")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("jobs create", flag.ContinueOnError)
		agentID := fs.String("agent-id", "", "Target agent UUID; empty means every active agent (see --any)")
		filePath := fs.String("file", "", "File with public IP targets, one IP per line")
		ipsText := fs.String("ips", "", "Comma-separated public IP targets")
		kind := fs.String("kind", "tcp_tls", "Probe kind: tcp_tls or dns")
		queryName := fs.String("query-name", "", "DNS query name (kind=dns)")
		queryType := fs.String("query-type", "A", "DNS query type: A, AAAA, CNAME, NS, MX, TXT or SOA")
		resolver := fs.String("resolver", "", "DNS resolver IP address (kind=dns)")
		dnsTCP := fs.Bool("dns-tcp", false, "Force TCP transport for DNS queries")
		profile := fs.String("profile", "quick", "Scan profile: quick, standard or full")
		portsText := fs.String("ports", "443", "Comma-separated ports")
		domain := fs.String("domain", "youtube.com", "SNI domain for DPI profiles")
		timeout := fs.String("timeout", "3s", "TCP/TLS timeout")
		workers := fs.Int("workers", 20, "Concurrent workers")
		controlDomain := fs.String("control-domain", "", "Control SNI (default example.com)")
		speedURL := fs.String("speed-url", "", "Download URL to test for throttling")
		speedControlURL := fs.String("speed-control-url", "", "Control download URL")
		runTimeout := fs.String("run-timeout", "30m", "Maximum job runtime")
		anyAgent := fs.Bool("any", false, "Without --agent-id, give the job to one agent instead of each")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var spec models.ScanJobSpec
		if strings.EqualFold(*kind, models.ProbeKindDNS) {
			spec = dnsJobSpec(*queryName, *queryType, *resolver, *timeout, *runTimeout, *dnsTCP)
		} else {
			targets, err := readJobTargets(*filePath, *ipsText)
			if err != nil {
				return err
			}
			ports, err := parseJobPorts(*portsText)
			if err != nil {
				return err
			}
			spec = profileSpec(*profile, targets, ports, *domain, *timeout, *workers, *runTimeout)
			spec.ControlDomain, spec.SpeedURL, spec.SpeedControlURL = *controlDomain, *speedURL, *speedControlURL
		}
		agentIDs := []string{*agentID}
		if *agentID == "" && !*anyAgent {
			agents, err := store.ListAgents(context.Background())
			if err != nil {
				return err
			}
			agentIDs = nil
			for _, agent := range agents {
				if agentEligibleForScheduling(agent, time.Now().UTC()) {
					agentIDs = append(agentIDs, agent.ID)
				}
			}
			if len(agentIDs) == 0 {
				return errors.New("no active agents seen in the last 24h")
			}
		}
		for _, id := range agentIDs {
			jobID, created, err := store.CreateScanJob(context.Background(), spec, id, "", "local-admin")
			if err != nil {
				return err
			}
			if !created {
				return errors.New("job was not created")
			}
			target := id
			if target == "" {
				target = "next eligible active agent"
			}
			if spec.EffectiveKind() == models.ProbeKindDNS {
				fmt.Printf("DNS job created: %s\nQuery: %s %s via %s (tcp=%t)\nTarget agent: %s\n",
					jobID, spec.DNSQueryName, spec.DNSQueryType, spec.DNSResolver, spec.DNSTCP, target)
			} else {
				fmt.Printf("Scan job created: %s\nTargets: %d\nPorts: %v\nProfile: %s\nTarget agent: %s\n", jobID, len(spec.Targets), spec.Ports, spec.Profile, target)
			}
		}
		return nil
	case "list":
		fs := flag.NewFlagSet("jobs list", flag.ContinueOnError)
		limit := fs.Int("limit", 100, "Maximum jobs to display")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		jobs, err := store.ListScanJobs(context.Background(), *limit)
		if err != nil {
			return err
		}
		if len(jobs) == 0 {
			fmt.Println("No scan jobs")
			return nil
		}
		fmt.Printf("%-36s %-10s %-10s %-36s %-8s %s\n", "ID", "PROFILE", "STATUS", "AGENT", "ATTEMPT", "CREATED (UTC)")
		for _, job := range jobs {
			agent := job.AssignedAgentID
			if agent == "" {
				agent = job.TargetAgentID
			}
			if agent == "" {
				agent = "any"
			}
			fmt.Printf("%-36s %-10s %-10s %-36s %-8d %s\n", job.ID, job.Spec.Profile, job.Status, agent, job.Attempt, job.CreatedAt.UTC().Format("2006-01-02 15:04:05"))
		}
		return nil
	default:
		return errors.New("usage: checkrkn-server jobs create|list")
	}
}

func readJobTargets(filePath, ipsText string) ([]string, error) {
	var targets []string
	if filePath != "" {
		file, err := os.Open(filePath)
		if err != nil {
			return nil, fmt.Errorf("open target file: %w", err)
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		lineNumber := 0
		for scanner.Scan() {
			lineNumber++
			value, err := models.ParseScanTarget(scanner.Text())
			if err != nil {
				return nil, fmt.Errorf("target file line %d: %w", lineNumber, err)
			}
			if value == "" {
				continue
			}
			targets = append(targets, value)
			if len(targets) > models.MaxScanJobTargets {
				return nil, fmt.Errorf("target file exceeds %d IP addresses", models.MaxScanJobTargets)
			}
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("read target file: %w", err)
		}
	} else if strings.TrimSpace(ipsText) != "" {
		for _, raw := range strings.Split(ipsText, ",") {
			value, err := models.ParseScanTarget(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid target: %w", err)
			}
			if value != "" {
				targets = append(targets, value)
			}
		}
	} else {
		return nil, errors.New("either --file or --ips is required")
	}
	if len(targets) == 0 {
		return nil, errors.New("target list is empty")
	}
	return targets, nil
}

func parseJobPorts(value string) ([]int, error) {
	parts := strings.Split(value, ",")
	ports := make([]int, 0, len(parts))
	seen := make(map[int]struct{}, len(parts))
	for _, part := range parts {
		port, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("invalid port %q", part)
		}
		if _, ok := seen[port]; ok {
			continue
		}
		seen[port] = struct{}{}
		ports = append(ports, port)
	}
	return ports, nil
}

// dnsJobSpec builds a kind=dns ScanJobSpec for `jobs create --kind dns`.
// The query name is the measured domain (allowlist-checked); the resolver is
// an infrastructure endpoint recorded for provenance. Validation happens in
// CreateScanJob -> spec.Validate, so this only assembles the fields.
func dnsJobSpec(queryName, queryType, resolver, timeout, runTimeout string, useTCP bool) models.ScanJobSpec {
	return models.ScanJobSpec{
		Kind:         models.ProbeKindDNS,
		DNSQueryName: strings.TrimSpace(queryName),
		DNSQueryType: strings.ToUpper(strings.TrimSpace(queryType)),
		DNSResolver:  strings.TrimSpace(resolver),
		DNSTCP:       useTCP,
		Timeout:      timeout,
		RunTimeout:   runTimeout,
	}
}

func profileSpec(profile string, targets []string, ports []int, domain, timeout string, workers int, runTimeout string) models.ScanJobSpec {
	profile = strings.ToLower(strings.TrimSpace(profile))
	spec := models.ScanJobSpec{
		Profile: profile, Targets: targets, Ports: ports, Domain: strings.TrimSpace(domain),
		Timeout: timeout, Workers: workers, ThrottleSamples: 5,
		ThrottleInterval: "50ms", RunTimeout: runTimeout,
	}
	switch profile {
	case "standard":
		spec.DoDPI = true
	case "full":
		spec.DoDPI = true
		spec.DoThrottle = true
		spec.DoRDNS = true
		spec.DoWhois = true
	}
	return spec
}

func (a *api) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.store.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "database is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "database": "ok", "time": time.Now().UTC()})
}

func (a *api) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var request models.AgentEnrollmentRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if strings.TrimSpace(request.EnrollmentToken) == "" {
		writeError(w, http.StatusBadRequest, "missing_enrollment_token", "enrollment_token is required")
		return
	}
	credential, err := a.store.RedeemEnrollmentToken(r.Context(), request.EnrollmentToken, request.RequestID, request.AgentToken, request.Metadata)
	if err != nil {
		if errors.Is(err, db.ErrInvalidEnrollmentToken) {
			writeError(w, http.StatusUnauthorized, "invalid_enrollment_token", err.Error())
			return
		}
		if errors.Is(err, db.ErrInvalidEnrollmentInput) {
			writeError(w, http.StatusBadRequest, "invalid_enrollment_request", err.Error())
			return
		}
		log.Printf("enrollment failed: %v", err)
		writeError(w, http.StatusInternalServerError, "enrollment_failed", "unable to complete enrollment")
		return
	}
	writeJSON(w, http.StatusCreated, models.AgentEnrollmentResponse{
		AgentID: credential.AgentID, Name: credential.Name, CreatedAt: time.Now().UTC(),
	})
}

func (a *api) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	agent, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	var heartbeat models.AgentHeartbeat
	if err := decodeReport(w, r, &heartbeat); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := a.store.RecordAgentHeartbeat(r.Context(), agent.ID, heartbeat); err != nil {
		if errors.Is(err, db.ErrAgentNotFound) {
			writeError(w, http.StatusUnauthorized, "agent_revoked", "agent is not active")
			return
		}
		if errors.Is(err, db.ErrInvalidNetworkObservation) {
			writeError(w, http.StatusBadRequest, "invalid_network_observation", err.Error())
			return
		}
		if errors.Is(err, db.ErrInvalidControlObservation) {
			writeError(w, http.StatusBadRequest, "invalid_control_observation", err.Error())
			return
		}
		log.Printf("heartbeat persistence failed for agent %s: %v", agent.ID, err)
		writeError(w, http.StatusInternalServerError, "heartbeat_failed", "unable to persist heartbeat")
		return
	}
	writeJSON(w, http.StatusOK, models.AgentHeartbeatResponse{OK: true, ServerTime: time.Now().UTC()})
}

func (a *api) handleJobs(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	agent, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	job, err := a.store.ClaimNextScanJob(r.Context(), agent.ID)
	if err != nil {
		log.Printf("claim scan job for agent %s: %v", agent.ID, err)
		writeError(w, http.StatusInternalServerError, "job_claim_failed", "unable to claim scan job")
		return
	}
	jobs := make([]models.ScanJob, 0, 1)
	if job != nil {
		jobs = append(jobs, *job)
	}
	writeJSON(w, http.StatusOK, models.AgentJobsResponse{Jobs: jobs})
}

// handleAgentAllowlist is retained for compatibility with older agents.
// It serves only manual rules from scan_target_rules; bulk IP lists are
// intentionally never serialized through this legacy endpoint. Current
// agents rely on the authoritative server-side check in handleJobStart.
func (a *api) handleAgentAllowlist(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	if _, ok := a.authenticate(w, r); !ok {
		return
	}
	rules, err := a.store.ActiveAllowlistRules(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "allowlist_failed", "unable to load allowlist")
		return
	}
	type agentRule struct {
		Kind   string `json:"kind"`
		Value  string `json:"value"`
		Action string `json:"action"`
	}
	out := make([]agentRule, 0, len(rules))
	for _, rule := range rules {
		out = append(out, agentRule{Kind: rule.Kind, Value: rule.Value, Action: rule.Action})
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (a *api) handleJobStart(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	agent, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	var request models.JobStartRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if request.Attempt < 1 {
		writeError(w, http.StatusBadRequest, "invalid_attempt", "attempt must be greater than zero")
		return
	}
	if err := a.store.StartScanJob(r.Context(), r.PathValue("jobID"), agent.ID, request.Attempt); err != nil {
		if errors.Is(err, db.ErrScanJobNotAssigned) || errors.Is(err, db.ErrScanJobNotFound) {
			writeError(w, http.StatusConflict, "job_lease_lost", "job is no longer leased to this agent")
			return
		}
		if errors.Is(err, db.ErrScanTargetDenied) {
			writeError(w, http.StatusForbidden, "scan_target_denied", "one or more job targets are no longer authorized")
			return
		}
		log.Printf("start scan job for agent %s: %v", agent.ID, err)
		writeError(w, http.StatusInternalServerError, "job_start_failed", "unable to start scan job")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"started": true})
}

func (a *api) handleJobComplete(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	agent, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	jobID := r.PathValue("jobID")
	var payload models.ReportPayload
	if err := decodeReport(w, r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if payload.JobID != "" && payload.JobID != jobID {
		writeError(w, http.StatusForbidden, "job_id_mismatch", "payload job_id does not match request path")
		return
	}
	if payload.JobAttempt < 1 {
		writeError(w, http.StatusBadRequest, "invalid_attempt", "job_attempt must be greater than zero")
		return
	}
	if payload.AgentID != "" && subtle.ConstantTimeCompare([]byte(payload.AgentID), []byte(agent.ID)) != 1 {
		writeError(w, http.StatusForbidden, "agent_id_mismatch", "payload agent_id does not match authenticated agent")
		return
	}
	if len(payload.Results) > models.MaxScanJobChecks {
		writeError(w, http.StatusRequestEntityTooLarge, "too_many_results", "report contains too many results")
		return
	}
	if err := models.ValidateRunConfig(payload.RunConfig); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_run_config", err.Error())
		return
	}
	payload.JobID = jobID
	payload.AgentID = agent.ID
	report := convertToReport(payload)
	source := sourceFromPayload(agent.ID, payload)
	duplicate, err := a.store.CompleteScanJob(r.Context(), jobID, agent.ID, payload.JobAttempt, report, source)
	if err != nil {
		if errors.Is(err, db.ErrScanJobInvalidResult) {
			writeError(w, http.StatusUnprocessableEntity, "invalid_job_results", err.Error())
			return
		}
		if errors.Is(err, db.ErrScanJobNotFound) {
			writeError(w, http.StatusNotFound, "job_not_found", "scan job does not exist")
			return
		}
		if errors.Is(err, db.ErrScanJobNotAssigned) {
			writeError(w, http.StatusConflict, "job_lease_lost", "job is no longer assigned to this agent")
			return
		}
		log.Printf("complete scan job %s for agent %s: %v", jobID, agent.ID, err)
		writeError(w, http.StatusInternalServerError, "job_completion_failed", "unable to persist job results")
		return
	}
	writeJSON(w, http.StatusAccepted, models.JobCompletionResponse{Accepted: true, Duplicate: duplicate})
}

func (a *api) handleJobFail(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	agent, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	var payload models.JobFailureRequest
	if err := decodeJSON(w, r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if strings.TrimSpace(payload.Error) == "" {
		writeError(w, http.StatusBadRequest, "missing_error", "error is required")
		return
	}
	if payload.Attempt < 1 {
		writeError(w, http.StatusBadRequest, "invalid_attempt", "attempt must be greater than zero")
		return
	}
	if err := a.store.FailScanJob(r.Context(), r.PathValue("jobID"), agent.ID, payload.Attempt, payload.Error); err != nil {
		if errors.Is(err, db.ErrScanJobNotAssigned) || errors.Is(err, db.ErrScanJobNotFound) {
			writeError(w, http.StatusConflict, "job_lease_lost", "job is no longer assigned to this agent")
			return
		}
		log.Printf("fail scan job for agent %s: %v", agent.ID, err)
		writeError(w, http.StatusInternalServerError, "job_failure_update_failed", "unable to update job state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"recorded": true})
}

func sourceFromPayload(agentID string, payload models.ReportPayload) *models.SourceInfo {
	return &models.SourceInfo{
		AgentID: agentID, IP: payload.SourceIP, Org: payload.SourceOrg,
		City: payload.SourceCity, Country: payload.SourceCountry,
		ASN: payload.SourceASN, ASNOrg: payload.SourceASNOrg,
		ProviderLabel: payload.SourceProviderLabel,
		ObservedAt:    payload.SourceNetworkObservedAt,
	}
}

func (a *api) handleReport(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	agent, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	var payload models.ReportPayload
	if err := decodeReport(w, r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if payload.AgentID != "" && subtle.ConstantTimeCompare([]byte(payload.AgentID), []byte(agent.ID)) != 1 {
		writeError(w, http.StatusForbidden, "agent_id_mismatch", "payload agent_id does not match authenticated agent")
		return
	}
	payload.AgentID = agent.ID
	if len(payload.Results) > 100000 {
		writeError(w, http.StatusRequestEntityTooLarge, "too_many_results", "report contains too many results")
		return
	}
	if err := models.ValidateRunConfig(payload.RunConfig); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_run_config", err.Error())
		return
	}

	report := convertToReport(payload)
	source := sourceFromPayload(agent.ID, payload)
	if err := a.store.SaveReport(report, source); err != nil {
		log.Printf("report save failed for agent %s: %v", agent.ID, err)
		writeError(w, http.StatusInternalServerError, "report_save_failed", "unable to persist report")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "agent_id": agent.ID})
}

func (a *api) authenticate(w http.ResponseWriter, r *http.Request) (*db.AgentRecord, bool) {
	authParts := strings.Fields(r.Header.Get("Authorization"))
	token := ""
	if len(authParts) == 2 && strings.EqualFold(authParts[0], "Bearer") {
		token = strings.TrimSpace(authParts[1])
	}
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-Agent-Token"))
	}
	if token == "" {
		writeError(w, http.StatusUnauthorized, "missing_credentials", "agent token required")
		return nil, false
	}
	agent, err := a.store.AuthenticateAgentToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "agent token is invalid or revoked")
		return nil, false
	}
	return agent, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	return decodeBody(w, r, destination, true)
}

// decodeReport ignores unknown fields so a newer agent can still deliver.
func decodeReport(w http.ResponseWriter, r *http.Request, destination any) error {
	return decodeBody(w, r, destination, false)
}

func decodeBody(w http.ResponseWriter, r *http.Request, destination any, strict bool) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	decoder := json.NewDecoder(r.Body)
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request must contain exactly one JSON value")
		}
		return err
	}
	return nil
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	return false
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func reportTargetCount(p models.ReportPayload) int {
	if p.TargetsCount > 0 {
		return p.TargetsCount
	}
	return len(p.Results)
}

func convertToReport(p models.ReportPayload) *models.Report {
	results := make([]models.ProbeResult, len(p.Results))
	copy(results, p.Results)
	timestamp := p.Timestamp.UTC()
	timestampText := ""
	if !p.Timestamp.IsZero() {
		timestampText = timestamp.Format(time.RFC3339Nano)
	}
	anomalies := 0
	for _, result := range results {
		if (result.Verdict != "" && result.Verdict != "OK") || !result.IsAlive || result.DPI.Fingerprinted || result.DPI.BlockedByIP ||
			result.DPI.BlockedBySNI || result.DPI.TLSClientBehaviorDiff ||
			result.DPI.SNIBehaviorDiff || result.DPI.AllHandshakesFailed || result.Throttle.IsThrottled || result.IsRKNInfra {
			anomalies++
		}
	}
	return &models.Report{
		Metadata: models.ReportMetadata{
			Timestamp:  timestampText,
			Targets:    reportTargetCount(p),
			Config:     p.RunConfig,
			DurationMs: p.DurationMs,
			Anomalies:  anomalies,
		},
		Results:   results,
		SpeedTest: p.SpeedTest,
	}
}

// runAllowlistAdminCommand manages scan-target allowlist rules.
// Usage:
//
//	checkrkn-server allowlist add --kind ip|cidr|domain --value V --action allow|deny [--list NAME] [--note TEXT] [--by WHO] [--provenance SRC]
//	checkrkn-server allowlist list [--list NAME] [--all]
//	checkrkn-server allowlist remove --id N
func runAllowlistAdminCommand(store *db.TSDBStore, args []string, configPath string) error {
	if len(args) == 0 {
		return errors.New("usage: checkrkn-server allowlist add|list|remove|import-ips|versions|rollback")
	}
	ctx := context.Background()
	switch args[0] {
	case "import-ips":
		fs := flag.NewFlagSet("allowlist import-ips", flag.ContinueOnError)
		filePath := fs.String("file", "", "Input file: one public IP address per line")
		list := fs.String("list", "", "Logical bulk allowlist name")
		source := fs.String("source", "", "Source identifier or URL")
		by := fs.String("by", "", "Operator identity confirming the list")
		prov := fs.String("provenance", "", "Authorization provenance")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *filePath == "" || *list == "" {
			return errors.New("--file and --list are required")
		}
		file, err := os.Open(*filePath)
		if err != nil {
			return fmt.Errorf("open IP list: %w", err)
		}
		defer file.Close()
		result, err := store.ImportScanTargetIPList(ctx, file, db.ScanTargetIPListImportOptions{
			ListName: *list, Source: *source, ConfirmedBy: *by, Provenance: *prov,
		})
		if err != nil {
			return err
		}
		fmt.Printf("activated allowlist %q version %d: %d unique IPs, %d duplicates, sha256=%s\n",
			result.ListName, result.Version, result.RecordCount, result.DuplicateCount, result.SourceSHA256)
		return nil
	case "versions":
		fs := flag.NewFlagSet("allowlist versions", flag.ContinueOnError)
		list := fs.String("list", "", "Filter by logical bulk allowlist name")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		versions, err := store.ListScanTargetIPListVersions(ctx, *list)
		if err != nil {
			return err
		}
		for _, item := range versions {
			fmt.Printf("list=%-24s version=%-5d status=%-7s ips=%-10d duplicates=%-8d by=%q source=%q provenance=%q sha256=%s\n",
				item.ListName, item.Version, item.Status, item.RecordCount, item.DuplicateCount,
				item.ConfirmedBy, item.Source, item.Provenance, item.SourceSHA256)
		}
		fmt.Printf("%d bulk list version(s)\n", len(versions))
		return nil
	case "deactivate":
		fs := flag.NewFlagSet("allowlist deactivate", flag.ContinueOnError)
		list := fs.String("list", "", "Logical bulk allowlist name to deactivate")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *list == "" {
			return errors.New("--list is required")
		}
		if err := store.DeactivateScanTargetIPList(ctx, *list); err != nil {
			return err
		}
		fmt.Printf("deactivated bulk allowlist %q; retained versions remain available for rollback\n", *list)
		return nil
	case "rollback":
		fs := flag.NewFlagSet("allowlist rollback", flag.ContinueOnError)
		list := fs.String("list", "", "Logical bulk allowlist name")
		version := fs.Int64("version", 0, "Previously imported version to activate")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *list == "" || *version < 1 {
			return errors.New("--list and a positive --version are required")
		}
		if err := store.ActivateScanTargetIPListVersion(ctx, *list, *version); err != nil {
			return err
		}
		fmt.Printf("activated allowlist %q version %d\n", *list, *version)
		return nil
	case "add":
		fs := flag.NewFlagSet("allowlist add", flag.ContinueOnError)
		kind := fs.String("kind", "", "Rule kind: ip, cidr or domain")
		value := fs.String("value", "", "Rule value (canonicalized on insert)")
		action := fs.String("action", "allow", "allow or deny")
		list := fs.String("list", "default", "Rule list name")
		note := fs.String("note", "", "Free-text note")
		by := fs.String("by", "", "Operator identity confirming the rule")
		prov := fs.String("provenance", "", "Where the target authorization came from")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *kind == "" || *value == "" {
			return errors.New("--kind and --value are required")
		}
		rule, err := store.CreateScanTargetRule(ctx, db.ScanTargetRule{
			Kind: *kind, Value: *value, Action: *action, ListName: *list,
			Note: *note, ConfirmedBy: *by, Provenance: *prov,
		})
		if err != nil {
			return err
		}
		fmt.Printf("allowlist rule %d: %s %s %s (list=%s, active=%v)\n",
			rule.ID, rule.Action, rule.Kind, rule.Value, rule.ListName, rule.Active)
		return nil
	case "list":
		fs := flag.NewFlagSet("allowlist list", flag.ContinueOnError)
		list := fs.String("list", "", "Filter by list name (empty = all)")
		all := fs.Bool("all", false, "Include inactive rules")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		rules, err := store.ListScanTargetRules(ctx, *list, !*all)
		if err != nil {
			return err
		}
		for _, r := range rules {
			state := "active"
			if !r.Active {
				state = "inactive"
			}
			fmt.Printf("%6d  %-6s %-5s %-40s list=%-12s %s\n", r.ID, r.Action, r.Kind, r.Value, r.ListName, state)
		}
		fmt.Printf("%d rule(s)\n", len(rules))
		return nil
	case "remove":
		fs := flag.NewFlagSet("allowlist remove", flag.ContinueOnError)
		id := fs.Int64("id", 0, "Rule ID to deactivate")
		_ = fs.String("config", configPath, "Path to config.yaml")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *id == 0 {
			return errors.New("--id is required")
		}
		if err := store.DeleteScanTargetRule(ctx, *id); err != nil {
			return err
		}
		fmt.Printf("allowlist rule %d deactivated\n", *id)
		return nil
	default:
		return errors.New("usage: checkrkn-server allowlist add|list|remove|import-ips|versions|rollback")
	}
}
