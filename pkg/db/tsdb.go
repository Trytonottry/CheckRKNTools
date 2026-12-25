package db

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ip_checker/pkg/models"
)

type TSDBStore struct {
	pool *pgxpool.Pool
}

func NewTSDBStore(connString string) (*TSDBStore, error) {
	config, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("ошибка парсинга строки подключения БД: %w", err)
	}

	config.MaxConns = 10
	config.MinConns = 2
	config.HealthCheckPeriod = 1 * time.Minute

	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return nil, fmt.Errorf("ошибка подключения к БД: %w", err)
	}

	store := &TSDBStore{pool: pool}
	if err := store.initSchema(); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ошибка инициализации схемы БД: %w", err)
	}
	if err := store.applyMigrations(context.Background()); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ошибка миграций БД: %w", err)
	}
	return store, nil
}

func (s *TSDBStore) initSchema() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin base schema initialization: %w", err)
	}
	defer tx.Rollback(ctx)

	// Serialize first-time schema creation when the bot and API start together.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, schemaMigrationLockKey); err != nil {
		return fmt.Errorf("lock base schema initialization: %w", err)
	}

	var timescaleInstalled bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'timescaledb')
	`).Scan(&timescaleInstalled); err != nil {
		return fmt.Errorf("check TimescaleDB extension: %w", err)
	}
	if !timescaleInstalled {
		return fmt.Errorf("TimescaleDB extension is not enabled in the target database; run CREATE EXTENSION timescaledb as a database administrator")
	}

	// Execute statements individually. pgx's default extended query protocol
	// does not accept a SQL string containing multiple commands.
	statements := []string{
		`CREATE TABLE IF NOT EXISTS scans (
			id BIGSERIAL PRIMARY KEY,
			time TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			duration_ms INTEGER,
			targets_count INTEGER,
			anomalies_count INTEGER,
			source_ip TEXT,
			source_org TEXT,
			source_location TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS results (
			time TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			scan_id BIGINT REFERENCES scans(id) ON DELETE CASCADE,
			ip TEXT NOT NULL,
			port INTEGER NOT NULL,
			is_alive BOOLEAN,
			error_type TEXT,
			total_ms REAL,
			country TEXT,
			asn BIGINT,
			asn_org TEXT,
			dpi_fingerprinted BOOLEAN,
			dpi_blocked_by_sni BOOLEAN,
			dpi_blocked_by_ip BOOLEAN,
			dpi_utls_success BOOLEAN,
			throttle_is_throttled BOOLEAN,
			throttle_jitter_ms REAL,
			throttle_loss_pct REAL,
			label_block_type TEXT
		)`,
		`SELECT create_hypertable('results', 'time', if_not_exists => TRUE)`,
		`CREATE INDEX IF NOT EXISTS idx_results_ip ON results(ip)`,
		`CREATE INDEX IF NOT EXISTS idx_results_scan ON results(scan_id)`,
		`CREATE INDEX IF NOT EXISTS idx_results_label ON results(label_block_type)`,
		`CREATE INDEX IF NOT EXISTS idx_scans_source ON scans(source_ip)`,
	}
	for i, statement := range statements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("initialize base schema statement %d: %w", i+1, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit base schema initialization: %w", err)
	}
	return nil
}

func (s *TSDBStore) SaveReport(report *models.Report, source *models.SourceInfo) error {
	if report == nil {
		return fmt.Errorf("report is nil")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin report transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := insertReportTx(ctx, tx, report, source); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit report transaction: %w", err)
	}
	return nil
}

// insertReportTx persists a report using the caller's transaction. Job completion
// uses the same transaction to atomically store measurements and mark the job done.
func insertReportTx(ctx context.Context, tx pgx.Tx, report *models.Report, source *models.SourceInfo) (int64, error) {
	// The hypertable time dimension is server receive time. Client clocks may
	// drift, so preserve the client-reported scan start in scans.client_timestamp.
	scanTime := time.Now().UTC()
	var clientTimestamp any
	if report.Metadata.Timestamp != "" {
		if parsed, parseErr := time.Parse(time.RFC3339Nano, report.Metadata.Timestamp); parseErr == nil {
			clientTimestamp = parsed.UTC()
		}
	}

	var agentID, sourceIP, sourceOrg, sourceASN any
	var sourceASNOrg, sourceProvider string
	var sourceNetworkObservedAt any
	location := "Unknown"
	if source != nil {
		if source.AgentID != "" {
			agentID = source.AgentID
		}
		if source.IP != "" {
			sourceIP = source.IP
		}
		if source.Org != "" {
			sourceOrg = source.Org
		}
		if source.ASN > 0 {
			sourceASN = int64(source.ASN)
		}
		sourceASNOrg = source.ASNOrg
		sourceProvider = source.ProviderLabel
		if !source.ObservedAt.IsZero() {
			sourceNetworkObservedAt = source.ObservedAt.UTC()
		}
		if source.City != "" || source.Country != "" {
			location = fmt.Sprintf("%s, %s", source.City, source.Country)
			location = strings.Trim(location, ", ")
		}
	}

	controlHealth := "unknown"
	measurementQuality := "unknown"
	var controlObservedAt any
	if id, ok := agentID.(string); ok && id != "" {
		var status string
		var observedAt time.Time
		err := tx.QueryRow(ctx, `
			SELECT status, observed_at
			FROM agent_control_checks
			WHERE agent_id = $1 AND observed_at >= $2
			ORDER BY observed_at DESC
			LIMIT 1
		`, id, scanTime.Add(-30*time.Minute)).Scan(&status, &observedAt)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("load recent agent control health: %w", err)
		}
		if err == nil {
			controlHealth = status
			controlObservedAt = observedAt
			if status == "healthy" {
				measurementQuality = "normal"
			} else {
				measurementQuality = "potentially_unreliable"
			}
		}
	}

	var scanID int64
	err := tx.QueryRow(ctx, `
		INSERT INTO scans (
            time, client_timestamp, agent_id, duration_ms, targets_count, anomalies_count,
            source_ip, source_org, source_location, source_asn, source_asn_org,
            source_provider_label, source_network_observed_at, run_config,
            control_health, control_observed_at, measurement_quality
        )
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17) RETURNING id`,
		scanTime, clientTimestamp, agentID, report.Metadata.DurationMs, report.Metadata.Targets,
		report.Metadata.Anomalies, sourceIP, sourceOrg, location,
		sourceASN, sourceASNOrg, sourceProvider, sourceNetworkObservedAt,
		runConfigJSON(report.Metadata.Config), controlHealth, controlObservedAt, measurementQuality).Scan(&scanID)
	if err != nil {
		return 0, fmt.Errorf("insert scan metadata: %w", err)
	}

	if speed := report.SpeedTest; speed != nil {
		if _, err := tx.Exec(ctx, `UPDATE scans SET speed_target_kbps = $2, speed_control_kbps = $3, speed_throttled = $4,
			speed_url = $5, speed_control_url = $6, speed_error = $7 WHERE id = $1`,
			scanID, speed.TargetKbps, speed.ControlKbps, speed.Throttled, speed.URL, speed.ControlURL, speed.Error); err != nil {
			return 0, fmt.Errorf("store speed test: %w", err)
		}
	}

	if len(report.Results) > 0 {
		rows := buildResultCopyRows(scanID, scanTime, report.Results)
		_, err = tx.CopyFrom(ctx,
			pgx.Identifier{"results"},
			[]string{
				"time", "scan_id", "ip", "port", "is_alive", "error_type", "error_detail",
				"total_ms", "tcp_handshake_ms", "country", "asn", "asn_org",
				"dpi_fingerprinted", "dpi_blocked_by_sni", "dpi_blocked_by_ip", "dpi_utls_success",
				"dpi_std_tls_no_sni_success", "dpi_tls_client_behavior_diff", "dpi_sni_behavior_diff",
				"throttle_is_throttled", "throttle_jitter_ms", "throttle_loss_pct",
				"reverse_dns", "whois_net_name", "whois_org", "is_rkn_infra", "label_block_type", "verdict",
				"observed_at", "methodology_version", "observations",
			},
			pgx.CopyFromRows(rows),
		)
		if err != nil {
			return 0, fmt.Errorf("bulk insert scan results: %w", err)
		}
	}
	return scanID, nil
}

func buildResultCopyRows(scanID int64, scanTime time.Time, results []models.ProbeResult) [][]any {
	rows := make([][]any, 0, len(results))
	for _, r := range results {
		var asn any
		if r.ASN > 0 {
			asn = int64(r.ASN)
		}
		rows = append(rows, []any{
			scanTime, scanID, r.IP, r.Port, r.IsAlive, r.ErrorType, r.ErrorDetail,
			r.TotalMs, r.TCPHandshakeMs, r.Country, asn, r.ASNOrg,
			r.DPI.Fingerprinted, r.DPI.BlockedBySNI, r.DPI.BlockedByIP, r.DPI.UTLSSuccess,
			r.DPI.StdTLSNoSNISuccess, r.DPI.TLSClientBehaviorDiff, r.DPI.SNIBehaviorDiff,
			r.Throttle.IsThrottled, r.Throttle.JitterMs, r.Throttle.PacketLossPct,
			r.ReverseDNS, r.WhoisNetName, r.WhoisOrg, r.IsRKNInfra, DetermineLabel(r), r.Verdict,
			r.ObservedAt, r.MethodologyVersion, rawObservations(r),
		})
	}
	return rows
}

// rawObservations keeps what was measured, separately from the verdict, so
// conclusions can be checked and recomputed later. "schema" and "probe" let a
// reader tell this layout from the ones later probe kinds will add.
func rawObservations(r models.ProbeResult) string {
	data, err := json.Marshal(struct {
		Schema        int                     `json:"schema"`
		Probe         string                  `json:"probe"`
		DPI           models.DPIAnalysis      `json:"dpi"`
		Throttle      models.ThrottleAnalysis `json:"throttle"`
		Observations  []models.Observation    `json:"observations,omitempty"`
		HTTPStatus    int                     `json:"http_status,omitempty"`
		HTTPBlockPage bool                    `json:"http_block_page,omitempty"`
		ErrorDetail   string                  `json:"error_detail,omitempty"`
	}{models.ObservationSchemaVersion, models.ProbeKindTCPTLS, r.DPI, r.Throttle, r.Observations, r.HTTPStatus, r.HTTPBlockPage, r.ErrorDetail})
	if err != nil {
		// Only non-finite floats can fail here, and those are rejected earlier.
		return "{}"
	}
	return string(data)
}

// runConfigJSON returns the JSONB value for scans.run_config, or nil (SQL NULL)
// when the run reported no configuration, as old agents and the legacy
// /report endpoint do.
func runConfigJSON(config map[string]string) any {
	if len(config) == 0 {
		return nil
	}
	data, err := json.Marshal(config)
	if err != nil {
		return nil
	}
	return string(data)
}

func DetermineLabel(r models.ProbeResult) string {
	if r.Verdict != "" && r.Verdict != "OK" {
		return r.Verdict
	}
	if r.DPI.BlockedByIP {
		return "IP_BLOCK"
	}
	if r.DPI.BlockedBySNI {
		return "SNI_BLOCK"
	}
	if r.DPI.Fingerprinted {
		return "FP_BLOCK"
	}
	if r.DPI.TLSClientBehaviorDiff {
		return "TLS_CLIENT_DIFF"
	}
	if r.DPI.SNIBehaviorDiff {
		return "SNI_BEHAVIOR_DIFF"
	}
	if r.DPI.AllHandshakesFailed {
		return "TLS_FAILED"
	}
	if r.Throttle.IsThrottled {
		return "THROTTLE"
	}
	if !r.IsAlive {
		return "DOWN"
	}
	return "OK"
}

func (s *TSDBStore) Ping(ctx context.Context) error {
	if s.pool == nil {
		return fmt.Errorf("database pool is not initialized")
	}
	return s.pool.Ping(ctx)
}

func (s *TSDBStore) Close() {
	if s.pool != nil {
		s.pool.Close()
	}
}

// ExportDatasetForML atomically writes the newest measurements in the column
// layout read by train_model.py.
func (s *TSDBStore) ExportDatasetForML(outputPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT total_ms::float8, COALESCE(throttle_jitter_ms, 0)::float8,
		       COALESCE(throttle_loss_pct, 0)::float8, COALESCE(asn, 0), label_block_type
		FROM results
		WHERE total_ms IS NOT NULL AND label_block_type IS NOT NULL
		ORDER BY time DESC
		LIMIT 100000
	`)
	if err != nil {
		return fmt.Errorf("query dataset: %w", err)
	}
	defer rows.Close()

	tmp, err := os.CreateTemp(filepath.Dir(outputPath), ".dataset-*.tmp")
	if err != nil {
		return fmt.Errorf("create dataset file: %w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	w := csv.NewWriter(tmp)
	if err := w.Write([]string{"total_ms", "jitter_ms", "loss_pct", "asn", "label_block_type"}); err != nil {
		return fmt.Errorf("write dataset header: %w", err)
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	for rows.Next() {
		var total, jitter, loss float64
		var asn int64
		var label string
		if err := rows.Scan(&total, &jitter, &loss, &asn, &label); err != nil {
			return fmt.Errorf("scan dataset row: %w", err)
		}
		if err := w.Write([]string{number(total), number(jitter), number(loss), strconv.FormatInt(asn, 10), label}); err != nil {
			return fmt.Errorf("write dataset row: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read dataset rows: %w", err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return fmt.Errorf("flush dataset: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close dataset: %w", err)
	}
	return os.Rename(tmp.Name(), outputPath)
}
