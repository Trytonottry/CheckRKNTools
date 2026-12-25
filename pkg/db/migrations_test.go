package db

import (
	"strings"
	"testing"
)

func TestAgentRegistryMigrationSplitsIntoSingleStatements(t *testing.T) {
	statements := splitMigrationStatements(agentRegistryMigration)
	if len(statements) < 10 {
		t.Fatalf("got %d migration statements, expected at least 10", len(statements))
	}
	for i, statement := range statements {
		if strings.TrimSpace(statement) == "" {
			t.Fatalf("statement %d is empty", i+1)
		}
		if strings.Contains(statement, ";") {
			t.Fatalf("statement %d still contains a semicolon: %q", i+1, statement)
		}
	}
}

func TestScanJobsMigrationContainsLeaseAndIdempotencyFields(t *testing.T) {
	for _, required := range []string{
		"CREATE TABLE IF NOT EXISTS scan_jobs",
		"lease_expires_at",
		"attempt_count",
		"max_attempts",
		"scan_id BIGINT REFERENCES scans(id)",
		"idx_scan_jobs_schedule_agent",
	} {
		if !strings.Contains(scanJobsMigration, required) {
			t.Errorf("scan jobs migration is missing %q", required)
		}
	}
}

func TestScanJobsMigrationPreservesClientTimeAndDPIObservations(t *testing.T) {
	for _, required := range []string{
		"client_timestamp TIMESTAMPTZ",
		"dpi_std_tls_no_sni_success",
		"dpi_tls_client_behavior_diff",
		"dpi_sni_behavior_diff",
	} {
		if !strings.Contains(scanJobsMigration, required) {
			t.Errorf("scan jobs migration is missing %q", required)
		}
	}
}

func TestRunConfigMigrationAddsNullableJSONBColumnOnly(t *testing.T) {
	statements := splitMigrationStatements(runConfigMigration)
	if len(statements) != 1 {
		t.Fatalf("got %d statements, want 1: %q", len(statements), statements)
	}
	statement := strings.ToUpper(statements[0])
	for _, required := range []string{"ALTER TABLE SCANS", "ADD COLUMN IF NOT EXISTS RUN_CONFIG JSONB"} {
		if !strings.Contains(statement, required) {
			t.Errorf("run_config migration is missing %q: %s", required, statements[0])
		}
	}
	if strings.Contains(statement, "NOT NULL") || strings.Contains(statement, "DROP") {
		t.Errorf("run_config migration must be additive and nullable: %s", statements[0])
	}
}

func TestAgentCapabilitiesMigrationIsAdditive(t *testing.T) {
	statements := splitMigrationStatements(agentCapabilitiesMigration)
	if len(statements) == 0 {
		t.Fatal("no migration statements")
	}
	statement := strings.ToUpper(statements[0])
	for _, required := range []string{"ALTER TABLE AGENTS", "ADD COLUMN IF NOT EXISTS CAPABILITIES"} {
		if !strings.Contains(statement, required) {
			t.Errorf("agent capabilities migration is missing %q: %s", required, statements[0])
		}
	}
	if strings.Contains(statement, "NOT NULL") {
		t.Errorf("agent capabilities migration must be nullable for existing agents: %s", statements[0])
	}
}

func TestVantageComparisonV2MigrationIncludesEvidenceAndIndependenceMetrics(t *testing.T) {
	for _, required := range []string{
		"CREATE OR REPLACE VIEW vantage_comparison",
		"methodology_version",
		"indeterminate_vantages",
		"agreement_vantages",
		"disagreement_vantages",
		"provider_diversity",
		"asn_diversity",
		"independence_hint",
		"measurement_quality",
	} {
		if !strings.Contains(vantageComparisonV2Migration, required) {
			t.Errorf("vantage comparison v2 migration is missing %q", required)
		}
	}
	if got := len(splitMigrationStatements(vantageComparisonV2Migration)); got != 1 {
		t.Fatalf("vantage comparison v2 migration has %d statements, want 1", got)
	}
}

func TestAgentControlChecksMigrationPersistsBoundedQualityContext(t *testing.T) {
	for _, required := range []string{
		"CREATE TABLE IF NOT EXISTS agent_control_checks",
		"agent_id UUID NOT NULL REFERENCES agents(id)",
		"observations JSONB NOT NULL",
		"idx_agent_control_checks_agent_time",
		"ADD COLUMN IF NOT EXISTS control_health",
		"ADD COLUMN IF NOT EXISTS measurement_quality",
	} {
		if !strings.Contains(agentControlChecksMigration, required) {
			t.Errorf("control checks migration is missing %q", required)
		}
	}
	if got := len(splitMigrationStatements(agentControlChecksMigration)); got != 5 {
		t.Fatalf("control checks migration has %d statements, want 5", got)
	}
}

func TestBulkScanTargetListsMigrationIsVersionedAndIndexed(t *testing.T) {
	for _, required := range []string{
		"CREATE TABLE IF NOT EXISTS scan_target_ip_lists",
		"UNIQUE (list_name, version)",
		"WHERE status = 'active'",
		"CREATE TABLE IF NOT EXISTS scan_target_ip_entries",
		"ip INET NOT NULL",
		"idx_scan_target_ip_entries_lookup",
		"idx_scan_target_rules_active_ip_value",
		"ON DELETE CASCADE",
	} {
		if !strings.Contains(bulkScanTargetListsMigration, required) {
			t.Errorf("bulk target list migration is missing %q", required)
		}
	}
	statements := splitMigrationStatements(bulkScanTargetListsMigration)
	if len(statements) != 6 {
		t.Fatalf("got %d statements, expected exactly 6", len(statements))
	}
}
