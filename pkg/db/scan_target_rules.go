package db

import (
	"context"
	"fmt"
	"time"

	"ip_checker/pkg/allowlist"
)

// ScanTargetRule is a persisted allowlist entry.
type ScanTargetRule struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	Value       string     `json:"value"`
	Action      string     `json:"action"`
	ListName    string     `json:"list_name"`
	Note        string     `json:"note"`
	Provenance  string     `json:"provenance"`
	ConfirmedBy string     `json:"confirmed_by"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	Active      bool       `json:"active"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// CreateScanTargetRule validates, canonicalizes and inserts a rule. The value
// is normalized via allowlist.NormalizeRule so stored forms are canonical.
func (s *TSDBStore) CreateScanTargetRule(ctx context.Context, in ScanTargetRule) (*ScanTargetRule, error) {
	value, err := allowlist.NormalizeRule(in.Kind, in.Value)
	if err != nil {
		return nil, err
	}
	if in.Action != "allow" && in.Action != "deny" {
		return nil, fmt.Errorf("action must be allow or deny")
	}
	if in.ListName == "" {
		in.ListName = "default"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scan target rule update: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bulkScanTargetActivationLockKey); err != nil {
		return nil, fmt.Errorf("lock scan target rule update: %w", err)
	}
	var out ScanTargetRule
	err = tx.QueryRow(ctx, `
		INSERT INTO scan_target_rules
			(kind, value, action, list_name, note, provenance,
			 confirmed_by, confirmed_at, active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,
		        CASE WHEN $7 <> '' THEN NOW() ELSE NULL END, $8)
		ON CONFLICT (kind, value, action, list_name) DO UPDATE SET
			note = EXCLUDED.note,
			provenance = EXCLUDED.provenance,
			confirmed_by = EXCLUDED.confirmed_by,
			confirmed_at = CASE WHEN EXCLUDED.confirmed_by <> ''
			                    THEN NOW() ELSE scan_target_rules.confirmed_at END,
			active = EXCLUDED.active,
			updated_at = NOW()
		RETURNING id, kind, value, action, list_name, note, provenance,
		          confirmed_by, confirmed_at, active, created_at, updated_at`,
		in.Kind, value, in.Action, in.ListName, bounded(in.Note, 2000),
		bounded(in.Provenance, 2000), bounded(in.ConfirmedBy, 200), true,
	).Scan(&out.ID, &out.Kind, &out.Value, &out.Action, &out.ListName,
		&out.Note, &out.Provenance, &out.ConfirmedBy, &out.ConfirmedAt,
		&out.Active, &out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("create scan target rule: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit scan target rule: %w", err)
	}
	return &out, nil
}

// ListScanTargetRules returns rules, optionally filtered by list_name and/or
// active-only.
func (s *TSDBStore) ListScanTargetRules(ctx context.Context, listName string, activeOnly bool) ([]ScanTargetRule, error) {
	query := `SELECT id, kind, value, action, list_name, note, provenance,
		confirmed_by, confirmed_at, active, created_at, updated_at
		FROM scan_target_rules WHERE TRUE`
	args := []any{}
	if listName != "" {
		args = append(args, listName)
		query += fmt.Sprintf(" AND list_name = $%d", len(args))
	}
	if activeOnly {
		query += " AND active"
	}
	query += " ORDER BY kind, value, action"
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list scan target rules: %w", err)
	}
	defer rows.Close()
	var out []ScanTargetRule
	for rows.Next() {
		var r ScanTargetRule
		if err := rows.Scan(&r.ID, &r.Kind, &r.Value, &r.Action, &r.ListName,
			&r.Note, &r.Provenance, &r.ConfirmedBy, &r.ConfirmedAt,
			&r.Active, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan scan target rule: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list scan target rules rows: %w", err)
	}
	return out, nil
}

// DeleteScanTargetRule deactivates a rule by id (soft delete keeps history).
func (s *TSDBStore) DeleteScanTargetRule(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin scan target rule deletion: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bulkScanTargetActivationLockKey); err != nil {
		return fmt.Errorf("lock scan target rule deletion: %w", err)
	}
	tag, err := tx.Exec(ctx,
		`UPDATE scan_target_rules SET active = FALSE, updated_at = NOW() WHERE id = $1 AND active`, id)
	if err != nil {
		return fmt.Errorf("delete scan target rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("scan target rule %d not found", id)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit scan target rule deletion: %w", err)
	}
	return nil
}

// ActiveAllowlistRules loads active rules as allowlist.Rule for matching.
func (s *TSDBStore) ActiveAllowlistRules(ctx context.Context) ([]allowlist.Rule, error) {
	dbRules, err := s.ListScanTargetRules(ctx, "", true)
	if err != nil {
		return nil, err
	}
	out := make([]allowlist.Rule, 0, len(dbRules))
	for _, r := range dbRules {
		out = append(out, allowlist.Rule{
			ID: r.ID, Kind: r.Kind, Value: r.Value, Action: r.Action,
			ListName: r.ListName, Active: r.Active,
		})
	}
	return out, nil
}
