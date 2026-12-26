package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"ip_checker/pkg/models"
)

func TestBuildCheckerArgsQuickProfile(t *testing.T) {
	spec := models.ScanJobSpec{
		Profile: "quick", Targets: []string{"8.8.8.8"}, Ports: []int{443, 8443},
		Timeout: "3s", Workers: 8, RunTimeout: "5m",
	}
	got := buildCheckerArgs(spec, "/tmp/targets.txt", "/tmp/report.json")
	want := []string{"-file", "/tmp/targets.txt", "-ports", "443,8443", "-timeout", "3s", "-workers", "8", "-o", "/tmp/report.json", "-rdns=false"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}

func TestBuildCheckerArgsFullProfile(t *testing.T) {
	spec := models.ScanJobSpec{
		Profile: "full", Targets: []string{"8.8.8.8"}, Ports: []int{443},
		Domain: "youtube.com", Timeout: "3s", Workers: 8, DoDPI: true,
		DoThrottle: true, DoRDNS: true, DoWhois: true,
		ThrottleSamples: 5, ThrottleInterval: "50ms", RunTimeout: "5m",
	}
	got := buildCheckerArgs(spec, "targets.txt", "report.json")
	joined := strings.Join(got, " ")
	for _, expected := range []string{"-dpi", "youtube.com", "-throttle", "-throttle-samples 5", "-throttle-interval 50ms", "-whois"} {
		if !strings.Contains(joined, expected) {
			t.Errorf("args %q do not contain %q", joined, expected)
		}
	}
	if strings.Contains(joined, "-rdns=false") {
		t.Fatal("full profile must keep reverse DNS enabled")
	}
}

func TestPersistJobResultUsesPrivateAtomicFile(t *testing.T) {
	dir := t.TempDir()
	a := &agentRuntime{}
	a.cfg.Agent.SpoolDir = dir
	payload := models.ReportPayload{JobID: "job-123", JobAttempt: 2, AgentID: "agent-123"}
	path, err := a.persistJobResult(payload.JobID, payload)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("spool file mode = %o, want 0600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got models.ReportPayload
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.JobID != payload.JobID || got.JobAttempt != 2 || got.AgentID != payload.AgentID {
		t.Fatalf("spooled payload mismatch: %+v", got)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("spool path directory = %q, want %q", filepath.Dir(path), dir)
	}
}

func fakeCheckerRuntime(t *testing.T, script string) *agentRuntime {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake checker is a shell script")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "fake-checker.sh")
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &agentRuntime{}
	a.cfg.Agent.CheckerBinary = binary
	a.cfg.Agent.SpoolDir = filepath.Join(dir, "spool")
	a.state.AgentID = "agent-1"
	return a
}

func testScanJob() models.ScanJob {
	return models.ScanJob{
		ID: "job-1", Attempt: 1,
		Spec: models.ScanJobSpec{
			Profile: "quick", Targets: []string{"8.8.8.8"}, Ports: []int{443},
			Timeout: "3s", Workers: 1, RunTimeout: "5m",
		},
	}
}

func TestExecuteScanJobForwardsSanitizedRunConfig(t *testing.T) {
	a := fakeCheckerRuntime(t, `#!/bin/sh
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2;;
    *) shift;;
  esac
done
cat > "$out" <<'JSON'
{"metadata":{"timestamp":"2026-12-15T10:00:00Z","targets":1,"ports":[443],
 "config":{"timeout":"3s","probe":"tcp_tls","bad key":"dropped","control_domain":"a\u0000b"},"duration_ms":5},
 "results":[{"ip":"8.8.8.8","port":443,"is_alive":true}]}
JSON
`)
	payload, err := a.executeScanJob(context.Background(), testScanJob(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := models.ValidateRunConfig(payload.RunConfig); err != nil {
		t.Fatalf("agent sent a run_config the server would reject: %v", err)
	}
	for key, want := range map[string]string{
		"timeout":                         "3s",
		"probe":                           "tcp_tls",
		"agent_version":                   agentVersion,
		"job_kind":                        models.ProbeKindTCPTLS,
		"control_domain":                  "a?b",
		"performance_sample_version":      "1",
		"performance_sample_targets":      "1",
		"performance_sample_duration_ms":  "5",
		"performance_targets_per_second":  "200.000",
		"performance_os":                  runtime.GOOS,
		"performance_arch":                runtime.GOARCH,
	} {
		if payload.RunConfig[key] != want {
			t.Errorf("run_config[%s] = %q, want %q", key, payload.RunConfig[key], want)
		}
	}
	if _, present := payload.RunConfig["bad key"]; present {
		t.Error("a key with an invalid name must be dropped, not sent")
	}
	if !strings.HasPrefix(payload.RunConfig["performance_profile_key"], "v1|"+runtime.GOOS+"/"+runtime.GOARCH+"|") {
		t.Errorf("unexpected performance profile key: %q", payload.RunConfig["performance_profile_key"])
	}
}
