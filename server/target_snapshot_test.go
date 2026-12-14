package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ip_checker/pkg/models"
)

func TestValidateSnapshotTargets(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "unique IPs",
			content: "1.1.1.1\n8.8.8.8\n9.9.9.9\n",
		},
		{
			name:    "duplicate IP without port",
			content: "1.1.1.1\n1.1.1.1\n",
			wantErr: "duplicate target",
		},
		{
			name:    "duplicate explicit port",
			content: "1.1.1.1 443\n1.1.1.1 443\n",
			wantErr: "duplicate target",
		},
		{
			name:    "default then explicit port",
			content: "1.1.1.1\n1.1.1.1 443\n",
			wantErr: "overlaps",
		},
		{
			name:    "explicit port then default",
			content: "1.1.1.1 443\n1.1.1.1\n",
			wantErr: "overlaps",
		},
		{
			name:    "different explicit ports",
			content: "1.1.1.1 443\n1.1.1.1 8443\n",
		},
		{
			name:    "IPv4 and IPv6",
			content: "1.1.1.1\n2606:4700:4700::1111\n",
		},
		{
			name:    "empty file",
			content: "",
			wantErr: "empty",
		},
		{
			name:    "invalid target",
			content: "not-an-ip\n",
			wantErr: "line 1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "targets.txt")

			if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
				t.Fatal(err)
			}

			_, err := validateSnapshotTargets(path)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestPrepareTargetSnapshot(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "targets.txt")

	content := "1.1.1.1\n8.8.8.8\n"
	if err := os.WriteFile(source, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	buildSpec := func(targets []string) models.ScanJobSpec {
		return models.ScanJobSpec{
			Profile:    "quick",
			Targets:    targets,
			Ports:      []int{443},
			Timeout:    "3s",
			Workers:    1,
			RunTimeout: "1m",
		}
	}

	snapshot, err := prepareTargetSnapshot(
		source,
		[]int{443},
		buildSpec,
	)
	if err != nil {
		t.Fatalf("prepare snapshot: %v", err)
	}

	if snapshot.targetCount != 2 {
		t.Fatalf("expected 2 targets, got %d", snapshot.targetCount)
	}

	if snapshot.batchCount != 1 {
		t.Fatalf("expected 1 batch, got %d", snapshot.batchCount)
	}

	if len(snapshot.sha256) != 64 {
		t.Fatalf("invalid SHA-256 length: %d", len(snapshot.sha256))
	}

	if _, err := os.Stat(snapshot.path); err != nil {
		t.Fatalf("snapshot does not exist: %v", err)
	}

	snapshotDir := snapshot.dir
	if err := snapshot.cleanup(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	if _, err := os.Stat(snapshotDir); !os.IsNotExist(err) {
		t.Fatalf("snapshot directory still exists: %v", err)
	}
}
