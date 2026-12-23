package db

import (
	"context"
	"errors"
	"os"
	"testing"

	"ip_checker/pkg/allowlist"
	"ip_checker/pkg/models"
)

func allowlistTestStore(t *testing.T) *TSDBStore {
	t.Helper()
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	// Jobs created with created_by='test' have no target agent and would
	// otherwise stay 'queued' forever, leaking into e2e runs that share
	// TEST_DB_URL. Cancel them when the test finishes.
	t.Cleanup(func() {
		_, _ = store.pool.Exec(context.Background(),
			"UPDATE scan_jobs SET status='cancelled', completed_at=NOW() WHERE created_by='test' AND status IN ('queued','leased','running')")
	})
	return store
}

// allowlistTestCleanup removes rules created during a test so they cannot
// leak into other tests (ActiveAllowlistRules is global).
func allowlistTestCleanup(t *testing.T, store *TSDBStore) *[]int64 {
	t.Helper()
	ids := &[]int64{}
	t.Cleanup(func() {
		for _, id := range *ids {
			_ = store.DeleteScanTargetRule(context.Background(), id)
		}
	})
	return ids
}

func allowRule(t *testing.T, store *TSDBStore, ids *[]int64, kind, value string) {
	t.Helper()
	rule, err := store.CreateScanTargetRule(context.Background(), ScanTargetRule{
		Kind: kind, Value: value, Action: "allow", ListName: "allowlist-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	*ids = append(*ids, rule.ID)
}

func denyRule(t *testing.T, store *TSDBStore, ids *[]int64, kind, value string) {
	t.Helper()
	rule, err := store.CreateScanTargetRule(context.Background(), ScanTargetRule{
		Kind: kind, Value: value, Action: "deny", ListName: "allowlist-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	*ids = append(*ids, rule.ID)
}

func specFor(targets ...string) models.ScanJobSpec {
	return models.ScanJobSpec{
		Profile: "quick", Targets: targets, Ports: []int{443},
		Timeout: "2s", Workers: 1, RunTimeout: "5m",
	}
}

func TestScanJobDeniedWithoutAllowlist(t *testing.T) {
	store := allowlistTestStore(t)
	ctx := context.Background()
	// Use a target unlikely to be allowed by other tests.
	_, _, err := store.CreateScanJob(ctx, specFor("198.51.100.77"), "", "", "test")
	if err == nil {
		t.Fatal("expected denial with no allow rule")
	}
	if !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("expected ErrScanTargetDenied, got %v", err)
	}
}

func TestScanJobAllowedByIPAndCIDR(t *testing.T) {
	store := allowlistTestStore(t)
	ctx := context.Background()
	ids := allowlistTestCleanup(t, store)
	allowRule(t, store, ids, "cidr", "203.0.113.0/24")
	allowRule(t, store, ids, "ip", "198.51.100.9")
	allowRule(t, store, ids, "ip", "2001:4860:4860::8888")

	for _, target := range []string{"203.0.113.5", "198.51.100.9", "2001:4860:4860::8888"} {
		_, created, err := store.CreateScanJob(ctx, specFor(target), "", "", "test")
		if err != nil {
			t.Fatalf("target %s should be allowed: %v", target, err)
		}
		if !created {
			t.Fatalf("target %s: expected created job", target)
		}
	}
	// Outside cidr denied.
	_, _, err := store.CreateScanJob(ctx, specFor("203.0.114.1"), "", "", "test")
	if !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("expected denial outside cidr, got %v", err)
	}
}

func TestScanJobDenyBeatsAllow(t *testing.T) {
	store := allowlistTestStore(t)
	ctx := context.Background()
	ids := allowlistTestCleanup(t, store)
	allowRule(t, store, ids, "cidr", "192.0.2.0/24")
	allowRule(t, store, ids, "ip", "192.0.2.99")
	denyRule(t, store, ids, "ip", "192.0.2.99")
	_, _, err := store.CreateScanJob(ctx, specFor("192.0.2.99"), "", "", "test")
	if !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("deny must win, got %v", err)
	}
	_, _, err = store.CreateScanJob(ctx, specFor("192.0.2.100"), "", "", "test")
	if err != nil {
		t.Fatalf("non-denied cidr member should pass: %v", err)
	}
}

func TestScanJobDomainFieldsChecked(t *testing.T) {
	store := allowlistTestStore(t)
	ctx := context.Background()
	ids := allowlistTestCleanup(t, store)
	allowRule(t, store, ids, "ip", "203.0.113.20")
	allowRule(t, store, ids, "domain", "example.com")

	spec := specFor("203.0.113.20")
	spec.Domain = "cdn.example.com" // subdomain allowed
	if _, _, err := store.CreateScanJob(ctx, spec, "", "", "test"); err != nil {
		t.Fatalf("allowed domain should pass: %v", err)
	}

	spec.Domain = "evil.org"
	if _, _, err := store.CreateScanJob(ctx, spec, "", "", "test"); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("unlisted domain must deny, got %v", err)
	}

	spec = specFor("203.0.113.20")
	spec.SpeedURL = "https://speed.example.com/file"
	spec.SpeedControlURL = "https://speed.example.com/control"
	if _, _, err := store.CreateScanJob(ctx, spec, "", "", "test"); err != nil {
		t.Fatalf("allowed speed urls should pass: %v", err)
	}
}

func TestCheckScanJobAllowedUnit(t *testing.T) {
	// Pure matcher path without DB rules (empty = deny).
	store := &TSDBStore{} // no pool; use checkSpecAgainstRules directly
	_ = store
	spec := specFor("1.2.3.4")
	if err := checkSpecAgainstRules(spec, nil); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("empty rules must deny, got %v", err)
	}
}

func TestBulkIPMembershipComplementsManualRules(t *testing.T) {
	spec := specFor("8.8.8.8", "1.1.1.1")
	rules := []allowlist.Rule{
		{Kind: "ip", Value: "1.1.1.1", Action: "deny", Active: true},
	}
	bulk := map[string]bool{"8.8.8.8": true}
	if err := checkSpecAgainstRulesAndBulk(spec, rules, bulk); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("manual deny must override bulk allow and default deny, got %v", err)
	}

	spec = specFor("8.8.8.8")
	if err := checkSpecAgainstRulesAndBulk(spec, nil, bulk); err != nil {
		t.Fatalf("bulk allow should satisfy default-deny for exact IP: %v", err)
	}
	spec = specFor("9.9.9.9")
	if err := checkSpecAgainstRulesAndBulk(spec, nil, bulk); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("IP absent from bulk list must remain denied, got %v", err)
	}
}
