package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func TestLoadAgentConfigRequiresHTTPS(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.yaml")
	if err := os.WriteFile(path, []byte(`server:
  url: "http://example.test"
agent:
  heartbeat_interval: "5m"
  network_poll_interval: "15m"
`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAgentConfig(path); err == nil {
		t.Fatal("expected insecure HTTP URL to be rejected")
	}
}

func TestLoadAgentConfigAllowsHTTPOnlyWhenExplicit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.yaml")
	data := []byte(`server:
  url: "http://127.0.0.1:8080"
agent:
  allow_insecure_http: true
  heartbeat_interval: "5m"
  network_poll_interval: "15m"
`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadAgentConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.URL != "http://127.0.0.1:8080" {
		t.Fatalf("unexpected URL: %s", cfg.Server.URL)
	}
}

func TestLoadAgentConfigRejectsNonPositiveIntervals(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.yaml")
	if err := os.WriteFile(path, []byte(`server:
  url: "https://example.test"
agent:
  heartbeat_interval: "0s"
  network_poll_interval: "15m"
`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAgentConfig(path); err == nil {
		t.Fatal("expected zero heartbeat interval to be rejected")
	}
}

func TestSaveAndLoadAgentStateUses0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "state.json")
	want := agentState{
		AgentID:    "123e4567-e89b-42d3-a456-426614174000",
		AgentToken: "agt_test-token",
		Name:       "test-agent",
		CreatedAt:  time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
	}
	if err := saveAgentState(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("state permissions = %o, want 0600", info.Mode().Perm())
	}
	got, err := loadAgentState(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.AgentID != want.AgentID || got.AgentToken != want.AgentToken || got.Name != want.Name {
		t.Fatalf("loaded state mismatch: got %+v want %+v", got, want)
	}
}

func TestLoadAgentStateRejectsPermissiveFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"agent_id":"id","agent_token":"token"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAgentState(path); err == nil {
		t.Fatal("expected permissive state file to be rejected")
	}
}

func TestPendingEnrollmentStateCanBeReloaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "state.json")
	want := agentState{
		AgentToken:          "agt_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
		EnrollmentRequestID: "123e4567-e89b-42d3-a456-426614174000",
		PendingEnrollment:   true,
	}
	if err := saveAgentState(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadAgentState(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.PendingEnrollment || got.AgentID != "" || got.EnrollmentRequestID != want.EnrollmentRequestID {
		t.Fatalf("unexpected pending state: %+v", got)
	}
}

func TestCurrentNetworkSnapshotReturnsCopy(t *testing.T) {
	want := &models.NetworkObservation{
		PublicIPv4: "203.0.113.10",
		ASN:        64500,
		ASNOrg:     "Example Network",
	}
	agent := &agentRuntime{network: want}
	got := agent.currentNetworkSnapshot()
	if got == nil {
		t.Fatal("expected cached network snapshot")
	}
	if got.PublicIPv4 != want.PublicIPv4 || got.ASN != want.ASN || got.ASNOrg != want.ASNOrg {
		t.Fatalf("snapshot = %+v, want %+v", got, want)
	}
	got.PublicIPv4 = "198.51.100.1"
	if agent.network.PublicIPv4 != want.PublicIPv4 {
		t.Fatal("snapshot must not expose the mutable cached pointer")
	}
}

func TestCurrentNetworkSnapshotNilWhenUnavailable(t *testing.T) {
	agent := &agentRuntime{}
	if got := agent.currentNetworkSnapshot(); got != nil {
		t.Fatalf("snapshot = %+v, want nil", got)
	}
}
