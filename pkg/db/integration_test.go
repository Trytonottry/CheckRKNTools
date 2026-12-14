package db

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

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
