package db

import (
	"context"
	"os"
	"testing"
)

func TestScanTargetRulesCRUD(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	listName := "rules-crud-" + t.Name()
	var createdIDs []int64
	t.Cleanup(func() {
		for _, id := range createdIDs {
			_ = store.DeleteScanTargetRule(ctx, id)
		}
	})

	// Create allow + deny, verify canonicalization.
	allowRule, err := store.CreateScanTargetRule(ctx, ScanTargetRule{
		Kind: "cidr", Value: "203.0.113.5/24", Action: "allow",
		ListName: listName, ConfirmedBy: "operator", Note: "n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if allowRule.Value != "203.0.113.0/24" {
		t.Fatalf("cidr not canonicalized: %q", allowRule.Value)
	}
	if allowRule.ConfirmedAt == nil {
		t.Fatal("confirmed_at should be set when confirmed_by given")
	}
	createdIDs = append(createdIDs, allowRule.ID)
	denyRule, err := store.CreateScanTargetRule(ctx, ScanTargetRule{
		Kind: "ip", Value: "203.0.113.10", Action: "deny", ListName: listName,
	})
	if err != nil {
		t.Fatal(err)
	}
	createdIDs = append(createdIDs, denyRule.ID)

	// Invalid inputs rejected.
	if _, err := store.CreateScanTargetRule(ctx, ScanTargetRule{Kind: "ip", Value: "bad", Action: "allow"}); err == nil {
		t.Fatal("expected error for bad ip")
	}
	if _, err := store.CreateScanTargetRule(ctx, ScanTargetRule{Kind: "ip", Value: "1.2.3.4", Action: "maybe"}); err == nil {
		t.Fatal("expected error for bad action")
	}

	// List filtered by list_name.
	rules, err := store.ListScanTargetRules(ctx, listName, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 2 {
		t.Fatalf("rules = %+v", rules)
	}

	// Active rules feed the matcher.
	active, err := store.ActiveAllowlistRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range active {
		if r.Kind == "cidr" && r.Value == "203.0.113.0/24" {
			found = true
		}
	}
	if !found {
		t.Fatal("active rules missing created cidr")
	}

	// Soft delete removes from active set.
	if err := store.DeleteScanTargetRule(ctx, denyRule.ID); err != nil {
		t.Fatal(err)
	}
	active, _ = store.ActiveAllowlistRules(ctx)
	for _, r := range active {
		if r.ID == denyRule.ID {
			t.Fatal("deleted rule still active")
		}
	}
	// Deleting again errors.
	if err := store.DeleteScanTargetRule(ctx, denyRule.ID); err == nil {
		t.Fatal("expected not-found on second delete")
	}
}
