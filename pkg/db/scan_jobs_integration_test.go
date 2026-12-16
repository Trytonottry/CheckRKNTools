package db

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func newReliabilityTestStore(t *testing.T) *TSDBStore {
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
	return store
}

func newReliabilityTestAgent(t *testing.T, store *TSDBStore, suffix string) string {
	t.Helper()
	ctx := context.Background()
	name := "job-reliability-" + suffix + "-" + time.Now().UTC().Format("150405.000000000")
	enrollment, err := store.CreateEnrollmentToken(ctx, name, "integration-test", time.Hour)
	if err != nil {
		t.Fatalf("create enrollment token: %v", err)
	}
	agentToken, err := newSecret("agt")
	if err != nil {
		t.Fatalf("generate agent token: %v", err)
	}
	requestID, err := newUUID()
	if err != nil {
		t.Fatalf("generate request ID: %v", err)
	}
	credential, err := store.RedeemEnrollmentToken(ctx, enrollment.Token, requestID, agentToken, models.AgentMetadata{
		Host: "reliability-test", OS: "linux", Arch: "amd64", Version: "test",
	})
	if err != nil {
		t.Fatalf("redeem enrollment token: %v", err)
	}
	t.Cleanup(func() {
		_, _ = store.pool.Exec(context.Background(), "DELETE FROM scan_jobs WHERE target_agent_id = $1 OR assigned_agent_id = $1", credential.AgentID)
		_, _ = store.pool.Exec(context.Background(), "DELETE FROM scans WHERE agent_id = $1", credential.AgentID)
		_, _ = store.pool.Exec(context.Background(), "DELETE FROM agents WHERE id = $1", credential.AgentID)
	})
	return credential.AgentID
}

func reliabilityTestSpec() models.ScanJobSpec {
	return models.ScanJobSpec{
		Profile:    "quick",
		Targets:    []string{"1.1.1.1"},
		Ports:      []int{443},
		Timeout:    "2s",
		Workers:    1,
		RunTimeout: "5m",
	}
}

func createReliabilityTestJob(t *testing.T, store *TSDBStore, targetAgentID string) string {
	t.Helper()
	id, created, err := store.CreateScanJob(context.Background(), reliabilityTestSpec(), targetAgentID, "", "integration-test")
	if err != nil {
		t.Fatalf("create scan job: %v", err)
	}
	if !created {
		t.Fatal("scan job was not created")
	}
	return id
}

func reliabilityTestReport() *models.Report {
	return &models.Report{Results: []models.ProbeResult{
		{IP: "1.1.1.1", Port: 443, IsAlive: true, TotalMs: 12.5},
	}}
}

func TestCompleteScanJobIsIdempotent(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "duplicate")
	jobID := createReliabilityTestJob(t, store, agentID)

	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || job == nil || job.ID != jobID {
		t.Fatalf("claim job = %#v, error = %v", job, err)
	}
	if err := store.StartScanJob(ctx, jobID, agentID, job.Attempt); err != nil {
		t.Fatalf("start job: %v", err)
	}

	duplicate, err := store.CompleteScanJob(ctx, jobID, agentID, job.Attempt, reliabilityTestReport(), nil)
	if err != nil || duplicate {
		t.Fatalf("first completion = duplicate %v, error %v; want false, nil", duplicate, err)
	}
	duplicate, err = store.CompleteScanJob(ctx, jobID, agentID, job.Attempt, reliabilityTestReport(), nil)
	if err != nil || !duplicate {
		t.Fatalf("second completion = duplicate %v, error %v; want true, nil", duplicate, err)
	}

	var scans int
	if err := store.pool.QueryRow(ctx, "SELECT COUNT(*) FROM scans WHERE id = (SELECT scan_id FROM scan_jobs WHERE id = $1)", jobID).Scan(&scans); err != nil {
		t.Fatal(err)
	}
	if scans != 1 {
		t.Fatalf("persisted scans = %d, want exactly 1", scans)
	}
}

func TestExpiredLeaseCanBeReassignedAndFencesPreviousAttempt(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	firstAgent := newReliabilityTestAgent(t, store, "lease-a")
	secondAgent := newReliabilityTestAgent(t, store, "lease-b")
	jobID := createReliabilityTestJob(t, store, "")

	first, err := store.ClaimNextScanJob(ctx, firstAgent)
	if err != nil || first == nil || first.ID != jobID {
		t.Fatalf("first claim = %#v, error = %v", first, err)
	}
	if err := store.StartScanJob(ctx, jobID, firstAgent, first.Attempt); err != nil {
		t.Fatalf("start first attempt: %v", err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET lease_expires_at = NOW() - INTERVAL '1 second' WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}

	second, err := store.ClaimNextScanJob(ctx, secondAgent)
	if err != nil || second == nil || second.ID != jobID {
		t.Fatalf("reassigned claim = %#v, error = %v", second, err)
	}
	if second.Attempt != first.Attempt+1 {
		t.Fatalf("reassigned attempt = %d, want %d", second.Attempt, first.Attempt+1)
	}

	if _, err := store.CompleteScanJob(ctx, jobID, firstAgent, first.Attempt, reliabilityTestReport(), nil); !errors.Is(err, ErrScanJobNotAssigned) {
		t.Fatalf("stale completion error = %v, want ErrScanJobNotAssigned", err)
	}
	if err := store.StartScanJob(ctx, jobID, secondAgent, second.Attempt); err != nil {
		t.Fatalf("new attempt should remain valid: %v", err)
	}
}

func TestExpiredLeaseAtMaximumAttemptsFailsJob(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "exhausted")
	jobID := createReliabilityTestJob(t, store, agentID)
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET max_attempts = 1 WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}

	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || job == nil {
		t.Fatalf("claim job = %#v, error = %v", job, err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET lease_expires_at = NOW() - INTERVAL '1 second' WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}
	retry, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil {
		t.Fatalf("claim after exhausted lease: %v", err)
	}
	if retry != nil {
		t.Fatalf("got another attempt after max_attempts: %#v", retry)
	}

	var status string
	var assignedAgent *string
	var leaseExpiresAt *time.Time
	if err := store.pool.QueryRow(ctx, "SELECT status, assigned_agent_id::text, lease_expires_at FROM scan_jobs WHERE id = $1", jobID).Scan(&status, &assignedAgent, &leaseExpiresAt); err != nil {
		t.Fatal(err)
	}
	if status != "failed" {
		t.Fatalf("job status = %q, want failed", status)
	}
	if assignedAgent != nil || leaseExpiresAt != nil {
		t.Fatalf("failed job retained assignment/lease: agent=%v lease=%v", assignedAgent, leaseExpiresAt)
	}
}

func TestFailScanJobQueuesRetryAndIncrementsAttempt(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "retry")
	jobID := createReliabilityTestJob(t, store, agentID)

	first, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || first == nil {
		t.Fatalf("first claim = %#v, error = %v", first, err)
	}
	if err := store.FailScanJob(ctx, jobID, agentID, first.Attempt, "temporary scanner failure"); err != nil {
		t.Fatalf("fail first attempt: %v", err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET scheduled_for = NOW() WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}

	second, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || second == nil {
		t.Fatalf("retry claim = %#v, error = %v", second, err)
	}
	if second.Attempt != first.Attempt+1 {
		t.Fatalf("retry attempt = %d, want %d", second.Attempt, first.Attempt+1)
	}
}

func TestRevokedAgentCannotClaimJobs(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "revoked")
	_ = createReliabilityTestJob(t, store, agentID)
	if err := store.RevokeAgent(ctx, agentID); err != nil {
		t.Fatalf("revoke agent: %v", err)
	}
	if job, err := store.ClaimNextScanJob(ctx, agentID); !errors.Is(err, ErrAgentNotFound) || job != nil {
		t.Fatalf("claim after revocation = %#v, %v; want nil, ErrAgentNotFound", job, err)
	}
}

func TestClaimScanJobCanRetryAfterCancelledDatabaseRequest(t *testing.T) {
	store := newReliabilityTestStore(t)
	agentID := newReliabilityTestAgent(t, store, "cancelled-context")
	jobID := createReliabilityTestJob(t, store, agentID)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.ClaimNextScanJob(cancelled, agentID); err == nil {
		t.Fatal("claim with cancelled context unexpectedly succeeded")
	}

	job, err := store.ClaimNextScanJob(context.Background(), agentID)
	if err != nil || job == nil || job.ID != jobID {
		t.Fatalf("claim retry = %#v, error = %v", job, err)
	}
}
