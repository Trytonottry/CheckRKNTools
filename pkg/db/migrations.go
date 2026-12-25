package db

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed migrations/001_agent_registry.sql
var agentRegistryMigration string

//go:embed migrations/002_scan_jobs.sql
var scanJobsMigration string

//go:embed migrations/003_verdicts.sql
var verdictsMigration string

//go:embed migrations/004_observations.sql
var observationsMigration string

//go:embed migrations/005_run_config.sql
var runConfigMigration string

//go:embed migrations/006_agent_capabilities.sql
var agentCapabilitiesMigration string

//go:embed migrations/007_dataset_snapshots.sql
var datasetSnapshotsMigration string

//go:embed migrations/008_dataset_refresh.sql
var datasetRefreshMigration string

//go:embed migrations/009_scan_target_rules.sql
var scanTargetRulesMigration string

//go:embed migrations/010_agent_ownership.sql
var agentOwnershipMigration string

//go:embed migrations/011_bulk_scan_target_lists.sql
var bulkScanTargetListsMigration string

//go:embed migrations/012_agent_control_checks.sql
var agentControlChecksMigration string

//go:embed migrations/013_vantage_comparison_v2.sql
var vantageComparisonV2Migration string

const schemaMigrationLockKey int64 = 0x43484B524E

type schemaMigration struct {
	version string
	sql     string
}

func (s *TSDBStore) applyMigrations(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS app_schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}

	migrations := []schemaMigration{
		{version: "001_agent_registry", sql: agentRegistryMigration},
		{version: "002_scan_jobs", sql: scanJobsMigration},
		{version: "003_verdicts", sql: verdictsMigration},
		{version: "004_observations", sql: observationsMigration},
		{version: "005_run_config", sql: runConfigMigration},
		{version: "006_agent_capabilities", sql: agentCapabilitiesMigration},
		{version: "007_dataset_snapshots", sql: datasetSnapshotsMigration},
		{version: "008_dataset_refresh", sql: datasetRefreshMigration},
		{version: "009_scan_target_rules", sql: scanTargetRulesMigration},
		{version: "010_agent_ownership", sql: agentOwnershipMigration},
		{version: "011_bulk_scan_target_lists", sql: bulkScanTargetListsMigration},
		{version: "012_agent_control_checks", sql: agentControlChecksMigration},
		{version: "013_vantage_comparison_v2", sql: vantageComparisonV2Migration},
	}
	for _, migration := range migrations {
		if err := s.applyMigration(ctx, migration); err != nil {
			return err
		}
	}
	return nil
}

func (s *TSDBStore) applyMigration(ctx context.Context, migration schemaMigration) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", migration.version, err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, schemaMigrationLockKey); err != nil {
		return fmt.Errorf("lock migration runner: %w", err)
	}

	var applied bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM app_schema_migrations WHERE version = $1)`,
		migration.version,
	).Scan(&applied); err != nil {
		return fmt.Errorf("check migration %s: %w", migration.version, err)
	}
	if applied {
		return tx.Commit(ctx)
	}

	for index, statement := range splitMigrationStatements(migration.sql) {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("apply migration %s statement %d: %w", migration.version, index+1, err)
		}
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO app_schema_migrations (version) VALUES ($1)`, migration.version,
	); err != nil {
		return fmt.Errorf("record migration %s: %w", migration.version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration %s: %w", migration.version, err)
	}
	return nil
}

// splitMigrationStatements is intentionally limited to plain DDL migrations.
// Procedural SQL blocks and semicolons inside quoted literals need a real SQL parser.
func splitMigrationStatements(source string) []string {
	parts := strings.Split(source, ";")
	statements := make([]string, 0, len(parts))
	for _, part := range parts {
		statement := strings.TrimSpace(part)
		if statement != "" {
			statements = append(statements, statement)
		}
	}
	return statements
}
