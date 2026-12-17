package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ip_checker/pkg/models"
)

func allowlistTestRuntime(t *testing.T, rules []map[string]string) *agentRuntime {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agents/allowlist" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"rules": rules})
	}))
	t.Cleanup(srv.Close)
	return &agentRuntime{
		client: &httpClient{client: srv.Client(), base: srv.URL},
		state:  agentState{AgentToken: "tok"},
	}
}

func rule(kind, value, action string) map[string]string {
	return map[string]string{"kind": kind, "value": value, "action": action}
}

func specWith(targets []string) models.ScanJobSpec {
	return models.ScanJobSpec{
		Profile: "quick", Targets: targets, Ports: []int{443},
		Timeout: "2s", Workers: 1, RunTimeout: "5m",
	}
}

func TestVerifyJobAllowedIP(t *testing.T) {
	a := allowlistTestRuntime(t, []map[string]string{
		rule("cidr", "203.0.113.0/24", "allow"),
		rule("ip", "198.51.100.9", "deny"),
	})
	if err := a.verifyJobAllowed(context.Background(), specWith([]string{"203.0.113.5"})); err != nil {
		t.Fatalf("allowed ip should pass: %v", err)
	}
	if err := a.verifyJobAllowed(context.Background(), specWith([]string{"203.0.114.1"})); err == nil {
		t.Fatal("outside cidr must be denied")
	}
	if err := a.verifyJobAllowed(context.Background(), specWith([]string{"198.51.100.9"})); err == nil {
		t.Fatal("deny rule must win")
	}
}

func TestVerifyJobAllowedEmptyRuleset(t *testing.T) {
	a := allowlistTestRuntime(t, nil)
	if err := a.verifyJobAllowed(context.Background(), specWith([]string{"203.0.113.5"})); err == nil {
		t.Fatal("empty allowlist must deny")
	}
}

func TestVerifyJobAllowedDomainResolves(t *testing.T) {
	// localhost resolves to 127.0.0.1 — not allowlisted → must deny.
	a := allowlistTestRuntime(t, []map[string]string{
		rule("domain", "localhost", "allow"),
	})
	spec := specWith([]string{"203.0.113.5"})
	spec.Domain = "localhost"
	// Target IP itself is not allowed either; give it a rule.
	a2 := allowlistTestRuntime(t, []map[string]string{
		rule("ip", "203.0.113.5", "allow"),
		rule("domain", "localhost", "allow"),
		rule("ip", "127.0.0.1", "allow"),
		rule("ip", "::1", "allow"),
	})
	if err := a2.verifyJobAllowed(context.Background(), spec); err != nil {
		t.Fatalf("localhost with all resolved ips allowed should pass: %v", err)
	}
	// Without 127.0.0.1 allowed, resolution must fail the check.
	if err := a.verifyJobAllowed(context.Background(), spec); err == nil {
		t.Fatal("resolved 127.0.0.1 not allowed must deny")
	}
}
