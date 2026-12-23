package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ip_checker/pkg/db"
	"ip_checker/pkg/models"
)

func TestDueScheduleSlotsAllowsShortCatchUpAndDeduplicates(t *testing.T) {
	now := time.Date(2026, 12, 11, 4, 5, 20, 0, time.UTC)
	got := dueScheduleSlots(now, []string{"04:00", "12:00", "04:00", "invalid"})
	if len(got) != 1 || !got[0].Equal(time.Date(2026, 12, 11, 4, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected due slots: %#v", got)
	}
}

func TestDueScheduleSlotsIgnoresOldAndFutureSlots(t *testing.T) {
	now := time.Date(2026, 12, 11, 4, 11, 0, 0, time.UTC)
	got := dueScheduleSlots(now, []string{"04:00", "12:00"})
	if len(got) != 0 {
		t.Fatalf("unexpected due slots outside catch-up window: %#v", got)
	}
}

func TestAgentEligibilityRequiresRecentHeartbeat(t *testing.T) {
	now := time.Now().UTC()
	recent := now.Add(-5 * time.Minute)
	stale := now.Add(-25 * time.Hour)
	if !agentEligibleForScheduling(db.AgentRecord{Status: "active", LastSeenAt: &recent}, now) {
		t.Fatal("recent active agent should be eligible")
	}
	if agentEligibleForScheduling(db.AgentRecord{Status: "active", LastSeenAt: &stale}, now) {
		t.Fatal("stale agent must not receive scheduled work")
	}
	if agentEligibleForScheduling(db.AgentRecord{Status: "revoked", LastSeenAt: &recent}, now) {
		t.Fatal("revoked agent must not receive scheduled work")
	}
	if agentEligibleForScheduling(db.AgentRecord{Status: "active"}, now) {
		t.Fatal("agent without heartbeat must not receive scheduled work")
	}
}

func writeTargetFile(t *testing.T, count int) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "targets.txt")

	var content strings.Builder
	for i := 0; i < count; i++ {
		fmt.Fprintf(&content, "198.18.%d.%d\n", i/256, i%256)
	}

	if err := os.WriteFile(path, []byte(content.String()), 0600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestForEachScheduledBatchSingleBatch(t *testing.T) {
	path := writeTargetFile(t, 3)

	var batches [][]string

	count, err := forEachScheduledBatch(path, []int{443}, func(index int, targets []string) error {
		batches = append(batches, append([]string(nil), targets...))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("expected 1 batch, got %d", count)
	}

	if len(batches) != 1 || len(batches[0]) != 3 {
		t.Fatalf("unexpected batches: %#v", batches)
	}
}

func TestForEachScheduledBatchSplitsByTargetLimit(t *testing.T) {
	total := models.MaxScanJobTargets + 1
	path := writeTargetFile(t, total)

	var sizes []int

	count, err := forEachScheduledBatch(path, []int{443}, func(index int, targets []string) error {
		sizes = append(sizes, len(targets))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if count != 2 {
		t.Fatalf("expected 2 batches, got %d", count)
	}

	if len(sizes) != 2 ||
		sizes[0] != models.MaxScanJobTargets ||
		sizes[1] != 1 {
		t.Fatalf("unexpected batch sizes: %v", sizes)
	}
}

func TestForEachScheduledBatchSplitsByCheckLimit(t *testing.T) {
	ports := make([]int, 32)
	for i := range ports {
		ports[i] = 1000 + i
	}

	targetsPerBatch := models.MaxScanJobChecks / len(ports)
	total := targetsPerBatch + 1
	path := writeTargetFile(t, total)

	var sizes []int

	count, err := forEachScheduledBatch(path, ports, func(index int, targets []string) error {
		sizes = append(sizes, len(targets))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if count != 2 {
		t.Fatalf("expected 2 batches, got %d", count)
	}

	if len(sizes) != 2 ||
		sizes[0] != targetsPerBatch ||
		sizes[1] != 1 {
		t.Fatalf("unexpected batch sizes: %v", sizes)
	}

	if sizes[0]*len(ports) > models.MaxScanJobChecks {
		t.Fatal("first batch exceeds MaxScanJobChecks")
	}
}

func TestForEachScheduledBatchRejectsInvalidTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "targets.txt")

	content := "198.18.0.1\nnot-an-ip\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	visited := 0

	_, err := forEachScheduledBatch(path, []int{443}, func(index int, targets []string) error {
		visited++
		return nil
	})

	if err == nil {
		t.Fatal("expected invalid target error")
	}

	if !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("expected line 2 in error, got: %v", err)
	}

	if visited != 0 {
		t.Fatalf("callback should not receive incomplete batch, visited=%d", visited)
	}
}

type fakeBulkIPList struct {
	ips []string
}

func (f fakeBulkIPList) ForEachScanTargetIP(_ context.Context, _ int64, visit func(string) error) error {
	for _, ip := range f.ips {
		if err := visit(ip); err != nil {
			return err
		}
	}
	return nil
}

func makePublicTestIPs(count int) []string {
	ips := make([]string, 0, count)
	for i := 0; i < count; i++ {
		ips = append(ips, fmt.Sprintf("198.18.%d.%d", (i/256)%256, i%256))
	}
	return ips
}

func TestForEachBulkIPBatchRespectsTargetLimit(t *testing.T) {
	var sizes []int
	count, err := forEachBulkIPBatch(context.Background(),
		fakeBulkIPList{ips: makePublicTestIPs(models.MaxScanJobTargets + 1)}, 1, []int{443},
		func(_ int, targets []string) error {
			sizes = append(sizes, len(targets))
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 || len(sizes) != 2 ||
		sizes[0] != models.MaxScanJobTargets || sizes[1] != 1 {
		t.Fatalf("unexpected bulk target batches: count=%d sizes=%v", count, sizes)
	}
}

func TestForEachBulkIPBatchRespectsCheckLimit(t *testing.T) {
	ports := make([]int, 32)
	for i := range ports {
		ports[i] = 1000 + i
	}
	targetsPerBatch := models.MaxScanJobChecks / len(ports)
	var sizes []int
	count, err := forEachBulkIPBatch(context.Background(),
		fakeBulkIPList{ips: makePublicTestIPs(targetsPerBatch + 1)}, 1, ports,
		func(_ int, targets []string) error {
			sizes = append(sizes, len(targets))
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 || len(sizes) != 2 ||
		sizes[0] != targetsPerBatch || sizes[1] != 1 {
		t.Fatalf("unexpected bulk check batches: count=%d sizes=%v", count, sizes)
	}
}

func TestAgentSupportsBulkIPTargetsRequiresCompatibleRelease(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{version: "0.3.1", want: false},
		{version: "v0.3.1", want: false},
		{version: "0.3.2", want: true},
		{version: "v0.3.2", want: true},
		{version: "0.3.10", want: true},
		{version: "0.4.0", want: true},
		{version: "1.0.0", want: true},
		{version: "0.3.2-rc1", want: false},
		{version: "dev", want: false},
		{version: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			if got := agentSupportsBulkIPTargets(tt.version); got != tt.want {
				t.Fatalf("agentSupportsBulkIPTargets(%q) = %v, want %v", tt.version, got, tt.want)
			}
		})
	}
}
