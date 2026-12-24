package db

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestScanTargetIPCopySourceStreamsCanonicalPublicIPs(t *testing.T) {
	source := &scanTargetIPCopySource{
		scanner: bufio.NewScanner(strings.NewReader("8.8.8.8\n\n# comment\n2001:4860:4860::8888\n")),
		hash:    sha256.New(),
	}
	var got []string
	for source.Next() {
		values, err := source.Values()
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, values[0].(netip.Prefix).Addr().String())
	}
	if err := source.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "8.8.8.8" || got[1] != "2001:4860:4860::8888" {
		t.Fatalf("unexpected streamed IPs: %#v", got)
	}
}

func TestScanTargetIPCopySourceRejectsNonPublicAddresses(t *testing.T) {
	for _, raw := range []string{
		"192.168.1.1", "127.0.0.1", "169.254.1.1",
		"224.0.0.1", "0.0.0.0", "not-an-ip",
	} {
		t.Run(raw, func(t *testing.T) {
			source := &scanTargetIPCopySource{
				scanner: bufio.NewScanner(strings.NewReader(raw + "\n")),
				hash:    sha256.New(),
			}
			if source.Next() {
				t.Fatalf("expected %q to be rejected", raw)
			}
			if source.Err() == nil {
				t.Fatalf("expected validation error for %q", raw)
			}
		})
	}
}

func TestScanTargetIPCopySourceHashNormalizesLineEndings(t *testing.T) {
	readHash := func(input string) string {
		source := &scanTargetIPCopySource{
			scanner: bufio.NewScanner(strings.NewReader(input)),
			hash:    sha256.New(),
		}
		for source.Next() {
		}
		if err := source.Err(); err != nil {
			t.Fatal(err)
		}
		return string(source.hash.Sum(nil))
	}
	if readHash("8.8.8.8\n") != readHash("8.8.8.8\r\n") {
		t.Fatal("expected normalized hash to ignore CRLF vs LF")
	}
}

func TestImportScanTargetIPListActivatesAtomicallyAndRollsBack(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	id, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	listName := "bulk-import-test-" + id
	t.Cleanup(func() {
		_, _ = store.pool.Exec(context.Background(),
			"DELETE FROM scan_target_rules WHERE list_name = $1", listName)
		_, _ = store.pool.Exec(context.Background(),
			"DELETE FROM scan_target_ip_lists WHERE list_name = $1", listName)
	})

	first, err := store.ImportScanTargetIPList(context.Background(),
		strings.NewReader("8.8.8.8\n1.1.1.1\n8.8.8.8\n"),
		ScanTargetIPListImportOptions{ListName: listName, Source: "test-source", Provenance: "authorized fixture", ConfirmedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 || first.RecordCount != 2 || first.DuplicateCount != 1 {
		t.Fatalf("unexpected first import result: %+v", first)
	}
	versions, err := store.ListScanTargetIPListVersions(context.Background(), listName)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0].Source != "test-source" ||
		versions[0].Provenance != "authorized fixture" || versions[0].ConfirmedBy != "test" {
		t.Fatalf("bulk list version history lost provenance: %+v", versions)
	}
	bulkAllowed, err := store.ActiveBulkAllowedIPs(context.Background(), []string{"8.8.8.8"})
	if err != nil {
		t.Fatal(err)
	}
	if !bulkAllowed["8.8.8.8"] {
		t.Fatalf("active bulk membership lookup missed imported IP: %#v", bulkAllowed)
	}
	var streamed []string
	if err := store.ForEachScanTargetIP(context.Background(), first.ID, func(ip string) error {
		streamed = append(streamed, ip)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(streamed) != 2 || streamed[0] != "1.1.1.1" || streamed[1] != "8.8.8.8" {
		t.Fatalf("bulk IP streaming must return host addresses without inet masks: %#v", streamed)
	}
	if err := store.CheckScanJobAllowed(context.Background(), specFor("8.8.8.8")); err != nil {
		t.Fatalf("active bulk list should authorize exact IP: %v", err)
	}
	deny, err := store.CreateScanTargetRule(context.Background(), ScanTargetRule{
		Kind: "ip", Value: "8.8.8.8", Action: "deny", ListName: listName, ConfirmedBy: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CheckScanJobAllowed(context.Background(), specFor("8.8.8.8")); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("manual deny must override bulk allow, got %v", err)
	}
	filtered, err := store.FilterActiveBulkIPTargets(context.Background(), first.ID, []string{"8.8.8.8", "1.1.1.1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0] != "1.1.1.1" {
		t.Fatalf("bulk scheduler should omit only the exact denied IP: %#v", filtered)
	}
	if err := store.DeleteScanTargetRule(context.Background(), deny.ID); err != nil {
		t.Fatal(err)
	}
	cidrDeny, err := store.CreateScanTargetRule(context.Background(), ScanTargetRule{
		Kind: "cidr", Value: "1.1.1.0/24", Action: "deny", ListName: listName, ConfirmedBy: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	filtered, err = store.FilterActiveBulkIPTargets(context.Background(), first.ID, []string{"8.8.8.8", "1.1.1.1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0] != "8.8.8.8" {
		t.Fatalf("bulk scheduler should omit only the CIDR-denied IP: %#v", filtered)
	}
	if err := store.DeleteScanTargetRule(context.Background(), cidrDeny.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := store.ImportScanTargetIPList(context.Background(),
		strings.NewReader("not-an-ip\n"),
		ScanTargetIPListImportOptions{ListName: listName, ConfirmedBy: "test"}); err == nil {
		t.Fatal("invalid import must fail")
	}
	active, err := store.GetActiveScanTargetIPList(context.Background(), listName)
	if err != nil {
		t.Fatal(err)
	}
	if active.Version != 1 {
		t.Fatalf("failed import changed active version: got %d, want 1", active.Version)
	}

	second, err := store.ImportScanTargetIPList(context.Background(),
		strings.NewReader("9.9.9.9\n"),
		ScanTargetIPListImportOptions{ListName: listName, ConfirmedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != 2 || second.RecordCount != 1 {
		t.Fatalf("unexpected second import result: %+v", second)
	}
	if err := store.ActivateScanTargetIPListVersion(context.Background(), listName, 1); err != nil {
		t.Fatal(err)
	}
	active, err = store.GetActiveScanTargetIPList(context.Background(), listName)
	if err != nil {
		t.Fatal(err)
	}
	if active.Version != 1 {
		t.Fatalf("rollback activated version %d, want 1", active.Version)
	}
	allowed, err := store.ActiveBulkAllowedIPs(context.Background(), []string{"8.8.8.8", "9.9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	if !allowed["8.8.8.8"] || allowed["9.9.9.9"] {
		t.Fatalf("unexpected active membership after rollback: %#v", allowed)
	}
}

func TestBulkIPListsAreAdditiveAndManualDenyIsGlobal(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	ctx := context.Background()

	idA, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	idB, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	listA, listB := "bulk-additive-a-"+idA, "bulk-additive-b-"+idB
	t.Cleanup(func() {
		_, _ = store.pool.Exec(context.Background(),
			"DELETE FROM scan_target_rules WHERE list_name = ANY($1::text[])", []string{listA, listB, "bulk-additive-manual-deny-" + idA})
		_, _ = store.pool.Exec(context.Background(),
			"DELETE FROM scan_target_ip_lists WHERE list_name = ANY($1::text[])", []string{listA, listB})
	})

	listAImport, err := store.ImportScanTargetIPList(ctx, strings.NewReader("8.8.8.8\n"),
		ScanTargetIPListImportOptions{ListName: listA, ConfirmedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportScanTargetIPList(ctx, strings.NewReader("1.1.1.1\n"),
		ScanTargetIPListImportOptions{ListName: listB, ConfirmedBy: "test"}); err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"8.8.8.8", "1.1.1.1"} {
		if err := store.CheckScanJobAllowed(ctx, specFor(ip)); err != nil {
			t.Fatalf("active list membership for %s should be additive: %v", ip, err)
		}
	}

	manualDeny, err := store.CreateScanTargetRule(ctx, ScanTargetRule{
		Kind: "ip", Value: "8.8.8.8", Action: "deny",
		ListName: "bulk-additive-manual-deny-" + idA, ConfirmedBy: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CheckScanJobAllowed(ctx, specFor("8.8.8.8")); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("manual deny from a separate list must override bulk allow: %v", err)
	}

	if err := store.DeleteScanTargetRule(ctx, manualDeny.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeactivateScanTargetIPList(ctx, listA); err != nil {
		t.Fatal(err)
	}
	filtered, err := store.FilterActiveBulkIPTargets(ctx, listAImport.ID, []string{"8.8.8.8"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 0 {
		t.Fatalf("deactivated pinned list must not yield scheduler targets: %#v", filtered)
	}
	if err := store.CheckScanJobAllowed(ctx, specFor("8.8.8.8")); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("deactivated bulk list must stop authorizing its IPs: %v", err)
	}
	if err := store.CheckScanJobAllowed(ctx, specFor("1.1.1.1")); err != nil {
		t.Fatalf("deactivating one list must not affect another active list: %v", err)
	}
	if err := store.ActivateScanTargetIPListVersion(ctx, listA, 1); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckScanJobAllowed(ctx, specFor("8.8.8.8")); err != nil {
		t.Fatalf("reactivated bulk list should authorize its IP after manual deny removal: %v", err)
	}
}
