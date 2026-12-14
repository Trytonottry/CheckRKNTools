package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
