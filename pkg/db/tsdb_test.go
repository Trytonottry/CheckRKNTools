package db

import (
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func TestBuildResultCopyRowsMatchesDatabaseColumnCount(t *testing.T) {
	checkedAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	probe := models.ProbeResult{
		IP: "203.0.113.8", Port: 443, IsAlive: true,
		TCPHandshakeMs: 21.5, TotalMs: 44.2, ASN: 15169, ASNOrg: "Google LLC",
		Country: "US", ReverseDNS: "dns.example", WhoisNetName: "EXAMPLE",
		WhoisOrg: "Example Org", DPI: models.DPIAnalysis{UTLSSuccess: true},
	}
	rows := buildResultCopyRows(42, checkedAt, []models.ProbeResult{probe})
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	if got, want := len(rows[0]), 28; got != want {
		t.Fatalf("row has %d values, want %d database columns", got, want)
	}
	if rows[0][0] != checkedAt || rows[0][1] != int64(42) || rows[0][8] != 21.5 {
		t.Fatalf("unexpected core values in CopyFrom row: %#v", rows[0][:10])
	}
}

func TestDetermineLabelUsesObservationNamesNotConfirmedBlocks(t *testing.T) {
	if got := DetermineLabel(models.ProbeResult{DPI: models.DPIAnalysis{TLSClientBehaviorDiff: true}}); got != "TLS_CLIENT_DIFF" {
		t.Fatalf("TLS behavior difference label = %q", got)
	}
	if got := DetermineLabel(models.ProbeResult{DPI: models.DPIAnalysis{SNIBehaviorDiff: true}}); got != "SNI_BEHAVIOR_DIFF" {
		t.Fatalf("SNI behavior difference label = %q", got)
	}
}
