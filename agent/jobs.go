package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ip_checker/pkg/models"
)

const (
	maxCommandOutput = 16 << 10
	journalTTL       = 48 * time.Hour
)

func (a *agentRuntime) journalPath(jobID string) string {
	return filepath.Join(a.cfg.Agent.SpoolDir, filepath.Base(jobID)+".partial.jsonl")
}

// runJobLoop polls the control plane and processes one leased job at a time.
// Heartbeats run independently in runHeartbeatLoop, so long scans do not hide liveness.
func (a *agentRuntime) runJobLoop(ctx context.Context) {
	interval, _ := time.ParseDuration(a.cfg.Agent.JobPollInterval)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if err := a.replaySpool(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("result spool delivery: %v", err)
		}
		job, err := a.pollNextJob(ctx)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				log.Printf("job polling failed: %v", err)
			}
		} else if job != nil {
			log.Printf("received scan job %s profile=%s targets=%d attempt=%d", job.ID, job.Spec.Profile, len(job.Spec.Targets), job.Attempt)
			a.processJob(ctx, *job)
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *agentRuntime) pollNextJob(ctx context.Context) (*models.ScanJob, error) {
	var response models.AgentJobsResponse
	endpoint := a.client.base + "/api/v1/agents/jobs"
	if err := getJSON(ctx, a.client.client, endpoint, a.state.AgentToken, &response); err != nil {
		return nil, err
	}
	if len(response.Jobs) == 0 {
		return nil, nil
	}
	job := response.Jobs[0]
	// The server re-issues an unfinished job. If its result only awaits
	// delivery, the spool replay handles it.
	if spooled, _ := filepath.Glob(filepath.Join(a.cfg.Agent.SpoolDir, filepath.Base(job.ID)+"-*.json")); len(spooled) > 0 {
		return nil, nil
	}
	if err := job.Spec.Validate(); err != nil {
		// An invalid server job is reported as failed rather than executed.
		_ = a.reportJobFailure(ctx, job.ID, job.Attempt, "agent rejected invalid job spec: "+err.Error())
		return nil, fmt.Errorf("server returned invalid job %s: %w", job.ID, err)
	}
	// The server re-authorizes the persisted job specification atomically
	// with the transition to running. Agents no longer download the global
	// allowlist, which may contain millions of exact IP entries.
	return &job, nil
}

func (a *agentRuntime) processJob(ctx context.Context, job models.ScanJob) {
	startEndpoint := a.client.base + "/api/v1/agents/jobs/" + job.ID + "/start"
	if err := postJSON(ctx, a.client.client, startEndpoint, a.state.AgentToken, models.JobStartRequest{Attempt: job.Attempt}, nil); err != nil {
		log.Printf("unable to acknowledge start for job %s: %v", job.ID, err)
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusForbidden {
			// The server cancels a job when its target authorization was revoked.
			// Do not report this as a transient failure or requeue it.
			return
		}
		if failErr := a.reportJobFailure(ctx, job.ID, job.Attempt, "start acknowledgement failed: "+err.Error()); failErr != nil {
			log.Printf("unable to release failed start for job %s; lease will expire: %v", job.ID, failErr)
		}
		return
	}

	// Refresh the source network immediately before measuring targets. If the
	// external discovery provider is temporarily unavailable, retain the last
	// known snapshot rather than losing the provider context for this scan.
	network := a.discoverNetwork(ctx)
	if network != nil {
		if err := a.sendHeartbeat(ctx, network); err != nil {
			log.Printf("pre-scan network heartbeat failed for job %s: %v", job.ID, err)
		}
	} else {
		network = a.currentNetworkSnapshot()
	}

	payload, err := a.executeScanJob(ctx, job, network)
	if err != nil {
		log.Printf("job %s execution failed: %v", job.ID, err)
		if failErr := a.reportJobFailure(ctx, job.ID, job.Attempt, err.Error()); failErr != nil {
			log.Printf("unable to report failure for job %s (lease will expire): %v", job.ID, failErr)
		}
		return
	}
	spoolPath, err := a.persistJobResult(job.ID, payload)
	if err != nil {
		log.Printf("job %s completed but local result could not be spooled: %v; reporting failure", job.ID, err)
		if failErr := a.reportJobFailure(ctx, job.ID, job.Attempt, "persist local result spool: "+err.Error()); failErr != nil {
			log.Printf("unable to report failure for job %s: %v", job.ID, failErr)
		}
		return
	}
	// The complete result is now spooled, so the journal is no longer needed.
	if err := os.Remove(a.journalPath(job.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("remove journal for job %s: %v", job.ID, err)
	}
	if err := a.deliverJobResult(ctx, spoolPath, payload); err != nil {
		log.Printf("job %s result retained in spool for retry: %v", job.ID, err)
		return
	}
	log.Printf("job %s completed and results acknowledged", job.ID)
}

// runConfigForReport combines the configuration the checker reported with what
// only the agent knows. It is sanitized so that describing the run can never
// make the server reject the measurements.
func runConfigForReport(checker map[string]string, spec models.ScanJobSpec) map[string]string {
	config := make(map[string]string, len(checker)+2)
	for key, value := range checker {
		config[key] = value
	}
	config["agent_version"] = agentVersion
	config["config_schema"] = runConfigSchema
	config["methodology_version"] = methodologyVersion
	config["probe"] = spec.EffectiveKind()
	config["job_kind"] = spec.EffectiveKind()
	return models.SanitizeRunConfig(config)
}

func runConfigForReportWithAdaptive(
	checker map[string]string,
	requested models.ScanJobSpec,
	effective models.ScanJobSpec,
	decision adaptiveDecision,
) map[string]string {
	config := runConfigForReport(checker, requested)
	config["adaptive_policy_version"] = "1"
	config["requested_timeout"] = requested.Timeout
	config["requested_workers"] = strconv.Itoa(requested.Workers)
	config["effective_timeout"] = effective.Timeout
	config["effective_workers"] = strconv.Itoa(effective.Workers)
	config["requested_do_throttle"] = strconv.FormatBool(requested.DoThrottle)
	config["effective_do_throttle"] = strconv.FormatBool(effective.DoThrottle)
	config["requested_throttle_samples"] = strconv.Itoa(requested.ThrottleSamples)
	config["effective_throttle_samples"] = strconv.Itoa(effective.ThrottleSamples)
	config["requested_throttle_interval"] = requested.ThrottleInterval
	config["effective_throttle_interval"] = effective.ThrottleInterval
	config["agent_cpu_count"] = strconv.Itoa(decision.CPUCount)
	config["control_health"] = decision.ControlStatus
	config["control_median_rtt_ms"] = strconv.FormatFloat(decision.ControlMedianRTTMs, 'f', 2, 64)
	config["adaptive_reasons"] = strings.Join(decision.Reasons, ",")
	if !decision.ControlObservedAt.IsZero() {
		config["control_observed_at"] = decision.ControlObservedAt.UTC().Format(time.RFC3339Nano)
	}
	return models.SanitizeRunConfig(config)
}

func (a *agentRuntime) executeScanJob(parent context.Context, job models.ScanJob, network *models.NetworkObservation) (models.ReportPayload, error) {
	var payload models.ReportPayload
	if err := job.Spec.Validate(); err != nil {
		return payload, fmt.Errorf("validate job spec: %w", err)
	}
	runTimeout, err := time.ParseDuration(job.Spec.RunTimeout)
	if err != nil {
		return payload, fmt.Errorf("parse job run_timeout: %w", err)
	}
	ctx, cancel := context.WithTimeout(parent, runTimeout)
	defer cancel()

	// DNS jobs are self-contained: they query a single resolver directly and
	// do not go through the ip_checker subprocess used for TCP/TLS scans.
	if job.Spec.EffectiveKind() == models.ProbeKindDNS {
		return a.executeDNSJob(ctx, job, network)
	}

	tempDir, err := os.MkdirTemp("", "checkrkntools-job-")
	if err != nil {
		return payload, fmt.Errorf("create job workspace: %w", err)
	}
	defer os.RemoveAll(tempDir)

	targetFile := filepath.Join(tempDir, "targets.txt")
	if err := os.WriteFile(targetFile, []byte(strings.Join(job.Spec.Targets, "\n")+"\n"), 0600); err != nil {
		return payload, fmt.Errorf("write job targets: %w", err)
	}
	reportFile := filepath.Join(tempDir, "report.json")
	effectiveSpec, adaptive := adaptScanParameters(job.Spec, a.currentControlCheck(), runtime.NumCPU(), time.Now().UTC())
	args := buildCheckerArgs(effectiveSpec, targetFile, reportFile)
	if err := os.MkdirAll(a.cfg.Agent.SpoolDir, 0700); err != nil {
		return payload, fmt.Errorf("create spool directory: %w", err)
	}
	journal := a.journalPath(job.ID)
	if data, err := os.ReadFile(journal); err == nil {
		log.Printf("resuming job %s: %d results already measured", job.ID, bytes.Count(data, []byte("\n")))
	}
	args = append(args, "-jsonl", journal)
	command := exec.CommandContext(ctx, a.cfg.Agent.CheckerBinary, args...)
	configureCommandCancellation(command)
	command.Stdout = io.Discard
	stderr := &cappedBuffer{limit: maxCommandOutput}
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return payload, fmt.Errorf("checker exceeded run_timeout %s", runTimeout)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return payload, fmt.Errorf("run checker: %w: %s", err, detail)
		}
		return payload, fmt.Errorf("run checker: %w", err)
	}

	data, err := os.ReadFile(reportFile)
	if err != nil {
		return payload, fmt.Errorf("read checker report: %w", err)
	}
	var report models.Report
	if err := json.Unmarshal(data, &report); err != nil {
		return payload, fmt.Errorf("decode checker report: %w", err)
	}
	if len(report.Results) == 0 {
		return payload, errors.New("checker returned an empty result set")
	}
	checkedAt, err := time.Parse(time.RFC3339Nano, report.Metadata.Timestamp)
	if err != nil {
		checkedAt = time.Now().UTC()
	}

	runConfig := runConfigForReportWithAdaptive(report.Metadata.Config, job.Spec, effectiveSpec, adaptive)
	if report.Metadata.DurationMs > 0 && report.Metadata.Targets > 0 {
		runConfig["performance_sample_version"] = "1"
		runConfig["performance_sample_targets"] = strconv.Itoa(report.Metadata.Targets)
		runConfig["performance_sample_duration_ms"] = strconv.FormatInt(report.Metadata.DurationMs, 10)
		targetsPerSecond := float64(report.Metadata.Targets) * 1000 / float64(report.Metadata.DurationMs)
		runConfig["performance_targets_per_second"] = strconv.FormatFloat(targetsPerSecond, 'f', 3, 64)
		runConfig["performance_profile_key"] = performanceProfileKey(job.Spec, effectiveSpec, network)
		runConfig["performance_cpu_count"] = strconv.Itoa(runtime.NumCPU())
		runConfig["performance_os"] = runtime.GOOS
		runConfig["performance_arch"] = runtime.GOARCH
	}
	payload = models.ReportPayload{
		JobID: job.ID, JobAttempt: job.Attempt, TaskID: job.ID, AgentID: a.state.AgentID,
		Timestamp: checkedAt.UTC(), DurationMs: report.Metadata.DurationMs,
		TargetsCount: report.Metadata.Targets, Ports: report.Metadata.Ports,
		RunConfig: models.SanitizeRunConfig(runConfig),
		Results:   report.Results, SpeedTest: report.SpeedTest,
	}
	if network != nil {
		if network.PublicIPv4 != "" {
			payload.SourceIP = network.PublicIPv4
		} else {
			payload.SourceIP = network.PublicIPv6
		}
		payload.SourceASN = network.ASN
		payload.SourceASNOrg = network.ASNOrg
		payload.SourceOrg = network.ASNOrg
		payload.SourceProviderLabel = network.ProviderLabel
		payload.SourceNetworkObservedAt = network.ObservedAt.UTC()
	}
	return payload, nil
}

// performanceProfileKey groups completed scans only when their workload and
// hardware/network context are comparable. It is metadata, not an agent identity.
func performanceProfileKey(requested, effective models.ScanJobSpec, network *models.NetworkObservation) string {
	provider := "unknown"
	asn := uint64(0)
	if network != nil {
		if network.ProviderLabel != "" {
			provider = strings.ToLower(strings.TrimSpace(network.ProviderLabel))
		}
		asn = network.ASN
	}
	return fmt.Sprintf(
		"v1|%s/%s|cpu=%d|kind=%s|profile=%s|ports=%v|dpi=%t|rdns=%t|whois=%t|throttle=%t:%d:%s|workers=%d|timeout=%s|provider=%s|asn=%d",
		runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), requested.EffectiveKind(),
		requested.Profile, requested.Ports, requested.DoDPI, requested.DoRDNS, requested.DoWhois,
		effective.DoThrottle, effective.ThrottleSamples, effective.ThrottleInterval,
		effective.Workers, effective.Timeout, provider, asn,
	)
}

func buildCheckerArgs(spec models.ScanJobSpec, targetFile, reportFile string) []string {
	ports := make([]string, 0, len(spec.Ports))
	for _, port := range spec.Ports {
		ports = append(ports, strconv.Itoa(port))
	}
	args := []string{
		"-file", targetFile,
		"-ports", strings.Join(ports, ","),
		"-timeout", spec.Timeout,
		"-workers", strconv.Itoa(spec.Workers),
		"-o", reportFile,
	}
	if !spec.DoRDNS {
		args = append(args, "-rdns=false")
	}
	if spec.DoWhois {
		args = append(args, "-whois")
	}
	if spec.DoDPI {
		args = append(args, "-dpi", "-domain", spec.Domain)
	}
	if spec.ControlDomain != "" {
		args = append(args, "-control-domain", spec.ControlDomain)
	}
	if spec.SpeedURL != "" {
		args = append(args, "-speed-url", spec.SpeedURL, "-speed-control-url", spec.SpeedControlURL)
	}
	if spec.DoThrottle {
		args = append(args,
			"-throttle",
			"-throttle-samples", strconv.Itoa(spec.ThrottleSamples),
			"-throttle-interval", spec.ThrottleInterval,
		)
	}
	return args
}

func (a *agentRuntime) reportJobFailure(ctx context.Context, jobID string, attempt int, reason string) error {
	if len(reason) > 2000 {
		reason = reason[:2000]
	}
	endpoint := a.client.base + "/api/v1/agents/jobs/" + jobID + "/fail"
	return postJSON(ctx, a.client.client, endpoint, a.state.AgentToken, models.JobFailureRequest{Attempt: attempt, Error: reason}, nil)
}

func (a *agentRuntime) persistJobResult(jobID string, payload models.ReportPayload) (string, error) {
	if err := os.MkdirAll(a.cfg.Agent.SpoolDir, 0700); err != nil {
		return "", fmt.Errorf("create spool directory: %w", err)
	}
	filename := fmt.Sprintf("%s-%03d.json", jobID, payload.JobAttempt)
	path := filepath.Join(a.cfg.Agent.SpoolDir, filename)
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal job result: %w", err)
	}
	if err := writePrivateFile(path, data); err != nil {
		return "", err
	}
	return path, nil
}

func (a *agentRuntime) replaySpool(ctx context.Context) error {
	entries, err := os.ReadDir(a.cfg.Agent.SpoolDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read spool directory: %w", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".partial.jsonl") {
			// Journals of jobs that were cancelled or gave up.
			if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > journalTTL {
				_ = os.Remove(filepath.Join(a.cfg.Agent.SpoolDir, entry.Name()))
			}
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(a.cfg.Agent.SpoolDir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			log.Printf("read spooled result %s: %v", entry.Name(), err)
			continue
		}
		var payload models.ReportPayload
		if err := json.Unmarshal(data, &payload); err != nil || payload.JobID == "" {
			log.Printf("invalid spooled result %s; leaving it for manual inspection", entry.Name())
			continue
		}
		if err := a.deliverJobResult(ctx, path, payload); err != nil {
			log.Printf("retry spooled result %s: %v", entry.Name(), err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}

func (a *agentRuntime) deliverJobResult(ctx context.Context, spoolPath string, payload models.ReportPayload) error {
	var response models.JobCompletionResponse
	endpoint := a.client.base + "/api/v1/agents/jobs/" + payload.JobID + "/complete"
	err := postJSON(ctx, a.client.client, endpoint, a.state.AgentToken, payload, &response)
	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && (statusErr.StatusCode == http.StatusConflict || statusErr.StatusCode == http.StatusNotFound) {
			// The lease was reassigned or the job was removed. Keeping this payload
			// would cause an infinite retry; the server has rejected this agent's lease.
			_ = os.Remove(spoolPath)
			return fmt.Errorf("server rejected stale job result with HTTP %d: %s", statusErr.StatusCode, statusErr.Body)
		}
		if errors.As(err, &statusErr) && (statusErr.StatusCode == http.StatusUnprocessableEntity || statusErr.StatusCode == http.StatusRequestEntityTooLarge) {
			// Retrying cannot help; keep the file for inspection outside the replay set.
			if renameErr := os.Rename(spoolPath, spoolPath+".rejected"); renameErr != nil {
				return fmt.Errorf("quarantine rejected result: %w", renameErr)
			}
		}
		return err
	}
	if err := os.Remove(spoolPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("server acknowledged result but spool cleanup failed: %w", err)
	}
	return nil
}

func getJSON(ctx context.Context, client *http.Client, endpoint, bearer string, response any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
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
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(response); err != nil {
		return fmt.Errorf("decode server response: %w", err)
	}
	return nil
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".result-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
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
	return os.Rename(tmpPath, path)
}

type httpStatusError struct {
	StatusCode int
	Body       string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("server returned HTTP %d: %s", e.StatusCode, e.Body)
}

type cappedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *cappedBuffer) Write(value []byte) (int, error) {
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			_, _ = b.buffer.Write(value[:remaining])
		} else {
			_, _ = b.buffer.Write(value)
		}
	}
	return len(value), nil
}

func (b *cappedBuffer) String() string { return b.buffer.String() }
