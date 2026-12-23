package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"ip_checker/pkg/models"
)

var (
	ErrScanJobNotFound      = errors.New("scan job not found")
	ErrScanJobNotAssigned   = errors.New("scan job is not assigned to this agent")
	ErrScanJobInvalid       = errors.New("scan job is invalid")
	ErrScanJobInvalidResult = errors.New("scan job result does not match assigned targets")
)

const (
	scanJobClaimLeaseDuration = 2 * time.Minute
	scanJobRunLeaseDuration   = 60 * time.Minute
)

type ScanJobRecord struct {
	models.ScanJob
	Status          string
	TargetAgentID   string
	AssignedAgentID string
	CreatedAt       time.Time
	ScheduledFor    time.Time
	CompletedAt     *time.Time
	ScanID          *int64
	FailureReason   string
}

func (s *TSDBStore) CreateScanJob(ctx context.Context, spec models.ScanJobSpec, targetAgentID, scheduleKey, createdBy string) (string, bool, error) {
	if err := spec.Validate(); err != nil {
		return "", false, fmt.Errorf("%w: %v", ErrScanJobInvalid, err)
	}
	// Stage 3: every job target and hostname must be covered by the active
	// allowlist. Default deny — an empty allowlist rejects all jobs.
	if err := s.CheckScanJobAllowed(ctx, spec); err != nil {
		return "", false, err
	}
	if len(spec.Targets) > models.MaxScanJobTargets {
		return "", false, ErrScanJobInvalid
	}
	if createdBy == "" {
		createdBy = "local-admin"
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return "", false, fmt.Errorf("marshal scan job spec: %w", err)
	}
	jobID, err := newUUID()
	if err != nil {
		return "", false, err
	}

	var targetAgent any
	if targetAgentID != "" {
		var status string
		if err := s.pool.QueryRow(ctx, `SELECT status FROM agents WHERE id = $1`, targetAgentID).Scan(&status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", false, ErrAgentNotFound
			}
			return "", false, fmt.Errorf("validate target agent: %w", err)
		}
		if status != "active" {
			return "", false, ErrAgentNotFound
		}
		targetAgent = targetAgentID
	}
	var schedule any
	if scheduleKey != "" {
		schedule = scheduleKey
	}
	var insertedID string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO scan_jobs (id, spec, target_agent_id, schedule_key, created_by)
		VALUES ($1, $2::jsonb, $3, $4, $5)
		ON CONFLICT (schedule_key, target_agent_id)
		WHERE schedule_key IS NOT NULL AND target_agent_id IS NOT NULL
		DO NOTHING
		RETURNING id::text
	`, jobID, string(specJSON), targetAgent, schedule, bounded(createdBy, 120)).Scan(&insertedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("insert scan job: %w", err)
	}
	return insertedID, true, nil
}

func (s *TSDBStore) ClaimNextScanJob(ctx context.Context, agentID string) (*models.ScanJob, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scan job claim: %w", err)
	}
	defer tx.Rollback(ctx)

	// Serialize claims per agent without taking a row lock on agents. A row
	// lock here could deadlock with job completion, which locks scan_jobs first
	// and then inserts scans referencing agents through a foreign key.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, agentID); err != nil {
		return nil, fmt.Errorf("lock agent job claims: %w", err)
	}
	var agentStatus string
	var capabilitiesJSON []byte
	if err := tx.QueryRow(ctx, `SELECT status, capabilities FROM agents WHERE id = $1`, agentID).Scan(&agentStatus, &capabilitiesJSON); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAgentNotFound
		}
		return nil, fmt.Errorf("check agent for job claim: %w", err)
	}
	if agentStatus != "active" {
		return nil, ErrAgentNotFound
	}
	supportedKinds := agentSupportedKinds(capabilitiesJSON)

	// An agent runs one job at a time, so one that polls while holding a lease
	// has restarted: hand the same attempt back so it can resume.
	var active models.ScanJob
	var activeSpec []byte
	err = tx.QueryRow(ctx, `
		SELECT id::text, spec, attempt_count, lease_expires_at FROM scan_jobs
		WHERE assigned_agent_id = $1
		  AND status IN ('leased', 'running')
		  AND lease_expires_at > NOW()
		LIMIT 1
	`, agentID).Scan(&active.ID, &activeSpec, &active.Attempt, &active.LeaseExpiresAt)
	switch {
	case err == nil:
		if err := json.Unmarshal(activeSpec, &active.Spec); err != nil {
			return nil, fmt.Errorf("decode scan job %s: %w", active.ID, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit re-issued job: %w", err)
		}
		return &active, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("check existing agent lease: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE scan_jobs
		SET status = 'cancelled', completed_at = NOW(),
		    failure_reason = 'expired before an agent picked it up'
		WHERE status = 'queued' AND schedule_key IS NOT NULL
		  AND scheduled_for <= NOW() - INTERVAL '12 hours'
	`); err != nil {
		return nil, fmt.Errorf("expire stale scheduled jobs: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE scan_jobs
		SET status = 'failed', completed_at = NOW(),
		    assigned_agent_id = NULL, lease_expires_at = NULL, started_at = NULL,
		    failure_reason = 'lease expired after maximum attempts'
		WHERE status IN ('leased', 'running')
		  AND lease_expires_at <= NOW()
		  AND attempt_count >= max_attempts
	`); err != nil {
		return nil, fmt.Errorf("expire exhausted scan jobs: %w", err)
	}

	var job models.ScanJob
	var specJSON []byte
	err = tx.QueryRow(ctx, `
		WITH candidate AS (
			SELECT id
			FROM scan_jobs
			WHERE scheduled_for <= NOW()
			  AND attempt_count < max_attempts
			  AND (target_agent_id IS NULL OR target_agent_id = $1)
			  AND COALESCE(NULLIF(spec->>'kind', ''), 'tcp_tls') = ANY($3::text[])
			  AND (
				status = 'queued'
				OR (status IN ('leased', 'running') AND lease_expires_at <= NOW())
			  )
			ORDER BY scheduled_for ASC, created_at ASC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE scan_jobs AS job
		SET status = 'leased',
		    assigned_agent_id = $1,
		    attempt_count = job.attempt_count + 1,
		    lease_expires_at = NOW() + make_interval(secs => $2::double precision),
		    started_at = NULL
		FROM candidate
		WHERE job.id = candidate.id
		RETURNING job.id::text, job.spec, job.attempt_count, job.lease_expires_at
	`, agentID, int64(scanJobClaimLeaseDuration.Seconds()), supportedKinds).Scan(&job.ID, &specJSON, &job.Attempt, &job.LeaseExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit empty scan job claim: %w", err)
		}
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim scan job: %w", err)
	}
	if err := json.Unmarshal(specJSON, &job.Spec); err != nil {
		return nil, fmt.Errorf("decode scan job %s: %w", job.ID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit scan job claim: %w", err)
	}
	return &job, nil
}

func (s *TSDBStore) StartScanJob(ctx context.Context, jobID, agentID string, attempt int) error {
	// A shared advisory lock keeps all allowlist mutations out while this
	// transaction authorizes the persisted spec and transitions it to running.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin scan job start: %w", err)
	}
	defer tx.Rollback(ctx)

	// Shared lock allows concurrent starts but excludes the short activation
	// phase of a bulk-list replacement.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, bulkScanTargetActivationLockKey); err != nil {
		return fmt.Errorf("lock allowlist authorization: %w", err)
	}

	var specJSON []byte
	err = tx.QueryRow(ctx, `
		SELECT spec FROM scan_jobs
		WHERE id = $1 AND assigned_agent_id = $2 AND attempt_count = $3
		  AND status IN ('leased', 'running') AND lease_expires_at > NOW()
		FOR UPDATE
	`, jobID, agentID, attempt).Scan(&specJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrScanJobNotAssigned
	}
	if err != nil {
		return fmt.Errorf("load assigned scan job before start: %w", err)
	}
	var spec models.ScanJobSpec
	if err := json.Unmarshal(specJSON, &spec); err != nil {
		return fmt.Errorf("decode assigned scan job before start: %w", err)
	}
	if err := spec.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrScanJobInvalid, err)
	}
	if err := checkScanJobAllowed(ctx, tx, spec); err != nil {
		if errors.Is(err, ErrScanTargetDenied) {
			if _, cancelErr := tx.Exec(ctx, `
				UPDATE scan_jobs
				SET status = 'cancelled', completed_at = NOW(),
				    assigned_agent_id = NULL, lease_expires_at = NULL,
				    failure_reason = 'target authorization revoked before start'
				WHERE id = $1 AND assigned_agent_id = $2 AND attempt_count = $3
			`, jobID, agentID, attempt); cancelErr != nil {
				return fmt.Errorf("cancel job with revoked target authorization: %w", cancelErr)
			}
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return fmt.Errorf("commit cancellation of unauthorized scan job: %w", commitErr)
			}
		}
		return err
	}

	result, err := tx.Exec(ctx, `
		UPDATE scan_jobs
		SET status = 'running', started_at = COALESCE(started_at, NOW()),
		    lease_expires_at = NOW() + make_interval(secs => $4::double precision)
		WHERE id = $1 AND assigned_agent_id = $2 AND attempt_count = $3
		  AND status IN ('leased', 'running') AND lease_expires_at > NOW()
	`, jobID, agentID, attempt, int64(scanJobRunLeaseDuration.Seconds()))
	if err != nil {
		return fmt.Errorf("start scan job: %w", err)
	}
	if result.RowsAffected() != 1 {
		return ErrScanJobNotAssigned
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit scan job start: %w", err)
	}
	return nil
}

func (s *TSDBStore) CompleteScanJob(ctx context.Context, jobID, agentID string, attempt int, report *models.Report, source *models.SourceInfo) (bool, error) {
	if report == nil {
		return false, fmt.Errorf("report is nil")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin scan job completion: %w", err)
	}
	defer tx.Rollback(ctx)

	var status, assignedAgent string
	var currentAttempt int
	var specJSON []byte
	err = tx.QueryRow(ctx, `
		SELECT status, COALESCE(assigned_agent_id::text, ''), attempt_count, spec
		FROM scan_jobs WHERE id = $1 FOR UPDATE
	`, jobID).Scan(&status, &assignedAgent, &currentAttempt, &specJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrScanJobNotFound
	}
	if err != nil {
		return false, fmt.Errorf("load scan job for completion: %w", err)
	}
	if assignedAgent != agentID || currentAttempt != attempt {
		return false, ErrScanJobNotAssigned
	}
	if status == "completed" {
		if err := tx.Commit(ctx); err != nil {
			return false, fmt.Errorf("commit duplicate scan completion: %w", err)
		}
		return true, nil
	}
	// A completed report may arrive after the run lease elapsed. It is still
	// safe to accept while this attempt remains current: ClaimNextScanJob locks
	// the same row and increments attempt_count before any reassignment.
	if status != "running" {
		return false, ErrScanJobNotAssigned
	}
	var spec models.ScanJobSpec
	if err := json.Unmarshal(specJSON, &spec); err != nil {
		return false, fmt.Errorf("decode scan job specification: %w", err)
	}
	if err := spec.ValidateResults(report.Results); err != nil {
		return false, fmt.Errorf("%w: %v", ErrScanJobInvalidResult, err)
	}

	scanID, err := insertReportTx(ctx, tx, report, source)
	if err != nil {
		return false, err
	}
	result, err := tx.Exec(ctx, `
		UPDATE scan_jobs
		SET status = 'completed', completed_at = NOW(), scan_id = $3,
		    lease_expires_at = NULL, failure_reason = ''
		WHERE id = $1 AND assigned_agent_id = $2 AND attempt_count = $4
	`, jobID, agentID, scanID, attempt)
	if err != nil {
		return false, fmt.Errorf("mark scan job completed: %w", err)
	}
	if result.RowsAffected() != 1 {
		return false, ErrScanJobNotAssigned
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit scan job completion: %w", err)
	}
	return false, nil
}

func (s *TSDBStore) FailScanJob(ctx context.Context, jobID, agentID string, attempt int, reason string) error {
	reason = strings.TrimSpace(reason)
	if len(reason) > 2000 {
		reason = reason[:2000]
	}
	result, err := s.pool.Exec(ctx, `
		UPDATE scan_jobs
		SET status = CASE WHEN attempt_count < max_attempts THEN 'queued' ELSE 'failed' END,
		    scheduled_for = CASE WHEN attempt_count < max_attempts
		        THEN NOW() + make_interval(secs => LEAST(300, GREATEST(15, attempt_count * 30))::double precision)
		        ELSE scheduled_for END,
		    assigned_agent_id = NULL,
		    lease_expires_at = NULL,
		    started_at = NULL,
		    completed_at = CASE WHEN attempt_count < max_attempts THEN NULL ELSE NOW() END,
		    failure_reason = $4
		WHERE id = $1 AND assigned_agent_id = $2 AND attempt_count = $3
		  AND status IN ('leased', 'running') AND lease_expires_at > NOW()
	`, jobID, agentID, attempt, reason)
	if err != nil {
		return fmt.Errorf("fail scan job: %w", err)
	}
	if result.RowsAffected() != 1 {
		return ErrScanJobNotAssigned
	}
	return nil
}

func (s *TSDBStore) ListScanJobs(ctx context.Context, limit int) ([]ScanJobRecord, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, spec, status, COALESCE(target_agent_id::text, ''),
		       COALESCE(assigned_agent_id::text, ''), created_at, scheduled_for,
		       completed_at, scan_id, failure_reason, attempt_count, lease_expires_at
		FROM scan_jobs
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list scan jobs: %w", err)
	}
	defer rows.Close()

	var jobs []ScanJobRecord
	for rows.Next() {
		var item ScanJobRecord
		var specJSON []byte
		var leaseExpiresAt, completedAt *time.Time
		var scanID *int64
		if err := rows.Scan(
			&item.ID, &specJSON, &item.Status, &item.TargetAgentID,
			&item.AssignedAgentID, &item.CreatedAt, &item.ScheduledFor,
			&completedAt, &scanID, &item.FailureReason,
			&item.Attempt, &leaseExpiresAt,
		); err != nil {
			return nil, fmt.Errorf("scan job row: %w", err)
		}
		if leaseExpiresAt != nil {
			item.LeaseExpiresAt = *leaseExpiresAt
		}
		item.CompletedAt = completedAt
		item.ScanID = scanID
		if err := json.Unmarshal(specJSON, &item.Spec); err != nil {
			return nil, fmt.Errorf("decode scan job %s: %w", item.ID, err)
		}
		jobs = append(jobs, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate scan jobs: %w", err)
	}
	return jobs, nil
}

// agentSupportedKinds returns the probe kinds an agent can execute. Agents
// that never advertised capabilities (NULL or empty JSONB array) are treated
// as supporting only the legacy tcp_tls kind, matching pre-capability agents.
func agentSupportedKinds(capabilitiesJSON []byte) []string {
	kinds := make([]string, 0, 1)
	if len(capabilitiesJSON) > 0 {
		var advertised []string
		if err := json.Unmarshal(capabilitiesJSON, &advertised); err == nil {
			seen := make(map[string]struct{}, len(advertised))
			for _, kind := range advertised {
				kind = strings.ToLower(strings.TrimSpace(kind))
				if !models.IsKnownProbeKind(kind) {
					continue
				}
				if _, dup := seen[kind]; dup {
					continue
				}
				seen[kind] = struct{}{}
				kinds = append(kinds, kind)
			}
		}
	}
	if len(kinds) == 0 {
		kinds = append(kinds, models.ProbeKindTCPTLS)
	}
	return kinds
}


// CreatedScanJob identifies a job inserted for one agent by the scheduler.
type CreatedScanJob struct {
	ID      string
	AgentID string
}

// CreateScanJobsForAgents validates one immutable batch once, then inserts
// jobs for all supplied agents in a single transaction. This avoids repeating
// the same 10k-target allowlist query for every agent.
func (s *TSDBStore) CreateScanJobsForAgents(ctx context.Context, spec models.ScanJobSpec, agentIDs []string, scheduleKey, createdBy string) ([]CreatedScanJob, error) {
	if len(agentIDs) == 0 {
		return nil, nil
	}
	if err := spec.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrScanJobInvalid, err)
	}
	if err := s.CheckScanJobAllowed(ctx, spec); err != nil {
		return nil, err
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("marshal scan job spec: %w", err)
	}
	if createdBy == "" {
		createdBy = "local-admin"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scheduler batch insertion: %w", err)
	}
	defer tx.Rollback(ctx)

	created := make([]CreatedScanJob, 0, len(agentIDs))
	for _, agentID := range agentIDs {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM agents WHERE id = $1 FOR SHARE`, agentID).Scan(&status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrAgentNotFound
			}
			return nil, fmt.Errorf("validate scheduler agent %s: %w", agentID, err)
		}
		if status != "active" {
			return nil, ErrAgentNotFound
		}
		jobID, err := newUUID()
		if err != nil {
			return nil, err
		}
		var insertedID string
		err = tx.QueryRow(ctx, `
			INSERT INTO scan_jobs (id, spec, target_agent_id, schedule_key, created_by)
			VALUES ($1, $2::jsonb, $3, $4, $5)
			ON CONFLICT (schedule_key, target_agent_id)
			WHERE schedule_key IS NOT NULL AND target_agent_id IS NOT NULL
			DO NOTHING
			RETURNING id::text
		`, jobID, string(specJSON), agentID, nullableString(scheduleKey), bounded(createdBy, 120)).Scan(&insertedID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("insert scheduler job for agent %s: %w", agentID, err)
		}
		created = append(created, CreatedScanJob{ID: insertedID, AgentID: agentID})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit scheduler batch insertion: %w", err)
	}
	return created, nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
