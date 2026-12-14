package main

import (
	"bufio"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"

	"ip_checker/pkg/models"
)

type targetSnapshot struct {
	dir         string
	path        string
	sha256      string
	targetCount int
	batchCount  int
}

func (s *targetSnapshot) cleanup() error {
	if s == nil || s.dir == "" {
		return nil
	}
	return os.RemoveAll(s.dir)
}

// prepareTargetSnapshot creates an immutable copy of the source file,
// validates global target uniqueness using SQLite, and validates all batches.
func prepareTargetSnapshot(
	sourcePath string,
	ports []int,
	buildSpec func([]string) models.ScanJobSpec,
) (*targetSnapshot, error) {
	if len(ports) == 0 {
		return nil, fmt.Errorf("ports list is empty")
	}
	if buildSpec == nil {
		return nil, fmt.Errorf("buildSpec is nil")
	}

	absPath, err := filepath.Abs(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("resolve target file path: %w", err)
	}

	tempDir, err := os.MkdirTemp(filepath.Dir(absPath), ".checkrkn-targets-*")
	if err != nil {
		return nil, fmt.Errorf("create snapshot directory: %w", err)
	}

	snapshot := &targetSnapshot{
		dir:  tempDir,
		path: filepath.Join(tempDir, "targets.txt"),
	}

	ok := false
	defer func() {
		if !ok {
			_ = snapshot.cleanup()
		}
	}()

	hash, err := copyTargetSnapshot(absPath, snapshot.path)
	if err != nil {
		return nil, err
	}
	snapshot.sha256 = hash

	targetCount, err := validateSnapshotTargets(snapshot.path)
	if err != nil {
		return nil, fmt.Errorf("validate target snapshot: %w", err)
	}
	snapshot.targetCount = targetCount

	batchCount, err := forEachScheduledBatch(
		snapshot.path,
		ports,
		func(_ int, targets []string) error {
			spec := buildSpec(targets)
			return spec.Validate()
		},
	)
	if err != nil {
		return nil, fmt.Errorf("validate snapshot batches: %w", err)
	}

	snapshot.batchCount = batchCount
	ok = true

	return snapshot, nil
}

func copyTargetSnapshot(sourcePath, destinationPath string) (string, error) {
	source, err := os.Open(sourcePath)
	if err != nil {
		return "", fmt.Errorf("open source target file: %w", err)
	}
	defer source.Close()

	destination, err := os.OpenFile(
		destinationPath,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		0600,
	)
	if err != nil {
		return "", fmt.Errorf("create target snapshot: %w", err)
	}

	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(destination, hash), source)
	syncErr := destination.Sync()
	closeErr := destination.Close()

	if copyErr != nil {
		return "", fmt.Errorf("copy target file: %w", copyErr)
	}
	if syncErr != nil {
		return "", fmt.Errorf("sync target snapshot: %w", syncErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("close target snapshot: %w", closeErr)
	}

	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func validateSnapshotTargets(snapshotPath string) (int, error) {
	dbPath := filepath.Join(filepath.Dir(snapshotPath), "targets.sqlite")

	store, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return 0, fmt.Errorf("open SQLite database: %w", err)
	}
	defer store.Close()

	store.SetMaxOpenConns(1)
	store.SetMaxIdleConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = OFF",
		"PRAGMA synchronous = OFF",
		"PRAGMA temp_store = FILE",
		"PRAGMA cache_size = -65536",
	}

	for _, pragma := range pragmas {
		if _, err := store.Exec(pragma); err != nil {
			return 0, fmt.Errorf("configure SQLite: %w", err)
		}
	}

	_, err = store.Exec(`
		CREATE TABLE targets (
			ip TEXT NOT NULL,
			port INTEGER NOT NULL,
			PRIMARY KEY (ip, port)
		) WITHOUT ROWID;

		CREATE TRIGGER reject_target_overlap
		BEFORE INSERT ON targets
		WHEN EXISTS (
			SELECT 1
			FROM targets
			WHERE ip = NEW.ip
			  AND (port = 0 OR NEW.port = 0)
			  AND port != NEW.port
		)
		BEGIN
			SELECT RAISE(ABORT, 'target overlaps existing entry');
		END;
	`)
	if err != nil {
		return 0, fmt.Errorf("initialize SQLite schema: %w", err)
	}

	insert, err := store.Prepare(
		"INSERT INTO targets (ip, port) VALUES (?, ?)",
	)
	if err != nil {
		return 0, fmt.Errorf("prepare target insert: %w", err)
	}
	defer insert.Close()

	file, err := os.Open(snapshotPath)
	if err != nil {
		return 0, fmt.Errorf("open snapshot for validation: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1<<20)

	lineNumber := 0
	targetCount := 0

	for scanner.Scan() {
		lineNumber++

		normalized, err := models.ParseScanTarget(scanner.Text())
		if err != nil {
			return 0, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		if normalized == "" {
			continue
		}

		fields := strings.Fields(normalized)
		ip := fields[0]
		port := 0

		if len(fields) == 2 {
			port, err = strconv.Atoi(fields[1])
			if err != nil {
				return 0, fmt.Errorf("line %d: invalid port: %w", lineNumber, err)
			}
		}

		if _, err := insert.Exec(ip, port); err != nil {
			if strings.Contains(err.Error(), "target overlaps existing entry") {
				return 0, fmt.Errorf(
					"line %d: target %q overlaps an existing entry for IP %s",
					lineNumber, normalized, ip,
				)
			}
			if strings.Contains(err.Error(), "UNIQUE constraint failed") {
				return 0, fmt.Errorf(
					"line %d: duplicate target %q",
					lineNumber, normalized,
				)
			}
			return 0, fmt.Errorf(
				"line %d: SQLite insert failed for %q: %w",
				lineNumber, normalized, err,
			)
		}

		targetCount++
	}

	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("read target snapshot: %w", err)
	}
	if targetCount == 0 {
		return 0, fmt.Errorf("target file is empty")
	}

	return targetCount, nil
}
