package db

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func TestSaveReportAndExportDataset(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	report := &models.Report{Results: []models.ProbeResult{
		{IP: "1.1.1.1", Port: 443, IsAlive: true, TotalMs: 12.5, ASN: 13335},
	}}
	if err := store.SaveReport(report, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "dataset.csv")
	if err := store.ExportDatasetForML(path); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) < 2 || records[0][4] != "label_block_type" {
		t.Fatalf("unexpected dataset: %v", records)
	}
}

// TestSaveReportRoundTripsTypedObservations proves the typed
// ProbeResult.Observations payload survives the JSONB write and can be read
// back, while the legacy envelope keys remain intact for older readers.
func TestSaveReportRoundTripsTypedObservations(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	observed := time.Now().UTC()
	report := &models.Report{
		Metadata: models.ReportMetadata{Timestamp: observed.Format(time.RFC3339Nano), Targets: 1},
		Results: []models.ProbeResult{{
			IP: "192.0.2.10", Port: 443, IsAlive: true, TCPHandshakeMs: 9.5, TotalMs: 20.0,
			HTTPStatus: 200,
			ObservedAt: &observed, MethodologyVersion: "test",
			Observations: []models.Observation{{
				Protocol: "tcp", Direction: "outbound", StartedAt: observed,
				TCP: &models.TCPObservation{
					Destination: "192.0.2.10:443", Success: true, ConnectMs: 9.5,
				},
			}},
		}},
	}
	if err := store.SaveReport(report, nil); err != nil {
		t.Fatal(err)
	}

	var raw string
	if err := store.pool.QueryRow(context.Background(),
		`SELECT observations::text FROM results WHERE ip = $1 ORDER BY time DESC LIMIT 1`,
		"192.0.2.10").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Schema       int                  `json:"schema"`
		Probe        string               `json:"probe"`
		DPI          models.DPIAnalysis   `json:"dpi"`
		Observations []models.Observation `json:"observations"`
		HTTPStatus   int                  `json:"http_status"`
	}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("stored observations are not valid JSON: %v", err)
	}
	if decoded.Probe != models.ProbeKindTCPTLS {
		t.Fatalf("probe kind = %q", decoded.Probe)
	}
	if len(decoded.Observations) != 1 || decoded.Observations[0].TCP == nil {
		t.Fatalf("typed observation missing from stored envelope: %s", raw)
	}
	if decoded.Observations[0].TCP.ConnectMs != 9.5 {
		t.Fatalf("tcp connect_ms = %v", decoded.Observations[0].TCP.ConnectMs)
	}
	if decoded.HTTPStatus != 200 {
		t.Fatalf("legacy http_status lost: %d", decoded.HTTPStatus)
	}
}
