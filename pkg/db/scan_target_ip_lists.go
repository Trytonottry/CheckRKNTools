package db

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ScanTargetIPListImportOptions describes an atomic replacement of one named
// bulk allowlist. Existing versions remain available for rollback.
const bulkScanTargetActivationLockKey int64 = 0x43484B524E495031

var normalizedLineFeed = []byte{'\n'}

type ScanTargetIPListImportOptions struct {
	ListName    string
	Source      string
	Provenance  string
	ConfirmedBy string
}

// ScanTargetIPListImportResult reports the activated immutable list version.
type ScanTargetIPListImportResult struct {
	ID             int64
	ListName       string
	Version        int64
	SourceSHA256   string
	RecordCount    int64
	DuplicateCount int64
}

// scanTargetIPCopySource validates and streams one public IP per input line.
// The hash covers normalized line contents followed by LF, independent of
// the source file's CRLF/LF convention.
type scanTargetIPCopySource struct {
	scanner *bufio.Scanner
	hash    hash.Hash
	line    int64
	ip      netip.Prefix
	err     error
}

func (s *scanTargetIPCopySource) Next() bool {
	for s.scanner.Scan() {
		s.line++
		raw := s.scanner.Bytes()
		_, _ = s.hash.Write(raw)
		_, _ = s.hash.Write(normalizedLineFeed)

		line := string(raw)
		value, _, _ := strings.Cut(line, "#")
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		ip := net.ParseIP(value)
		if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() ||
			ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
			ip.IsUnspecified() || ip.IsMulticast() {
			s.err = fmt.Errorf("line %d: %q is not a public unicast IP address", s.line, value)
			return false
		}
		addr, err := netip.ParseAddr(ip.String())
		if err != nil {
			s.err = fmt.Errorf("line %d: normalize IP: %w", s.line, err)
			return false
		}
		s.ip = netip.PrefixFrom(addr, addr.BitLen())
		return true
	}
	if err := s.scanner.Err(); err != nil {
		s.err = fmt.Errorf("read input at line %d: %w", s.line+1, err)
	}
	return false
}

func (s *scanTargetIPCopySource) Values() ([]any, error) {
	return []any{s.ip}, nil
}

func (s *scanTargetIPCopySource) Err() error { return s.err }

// ImportScanTargetIPList streams an exact-IP allowlist into PostgreSQL using
// COPY and activates the new version in the same transaction. Invalid input
// aborts the transaction; duplicate addresses are collapsed in SQL.
func (s *TSDBStore) ImportScanTargetIPList(ctx context.Context, input io.Reader, options ScanTargetIPListImportOptions) (*ScanTargetIPListImportResult, error) {
	options.ListName = strings.TrimSpace(options.ListName)
	if options.ListName == "" {
		return nil, fmt.Errorf("list name is required")
	}
	if len(options.ListName) > 120 {
		return nil, fmt.Errorf("list name must be at most 120 bytes")
	}
	if input == nil {
		return nil, fmt.Errorf("input is required")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin bulk IP import: %w", err)
	}
	defer tx.Rollback(ctx)

	// Serialize imports for the same logical list. The global activation lock
	// is acquired only after COPY, so large imports do not block job starts.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, options.ListName); err != nil {
		return nil, fmt.Errorf("lock bulk IP list: %w", err)
	}
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE scan_target_ip_import_stage (ip INET NOT NULL) ON COMMIT DROP`); err != nil {
		return nil, fmt.Errorf("create bulk IP staging table: %w", err)
	}

	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	source := &scanTargetIPCopySource{scanner: scanner, hash: sha256.New()}
	copied, err := tx.CopyFrom(ctx, pgx.Identifier{"scan_target_ip_import_stage"}, []string{"ip"}, source)
	if err != nil {
		return nil, fmt.Errorf("copy bulk IP input: %w", err)
	}
	if err := source.Err(); err != nil {
		return nil, err
	}
	if copied == 0 {
		return nil, fmt.Errorf("bulk IP input contains no addresses")
	}

	var rawCount, uniqueCount int64
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*), COUNT(DISTINCT ip) FROM scan_target_ip_import_stage
	`).Scan(&rawCount, &uniqueCount); err != nil {
		return nil, fmt.Errorf("count staged IPs: %w", err)
	}
	if uniqueCount == 0 {
		return nil, fmt.Errorf("bulk IP input contains no addresses")
	}

	var version int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(version), 0) + 1
		FROM scan_target_ip_lists WHERE list_name = $1
	`, options.ListName).Scan(&version); err != nil {
		return nil, fmt.Errorf("allocate bulk IP list version: %w", err)
	}

	hash := hex.EncodeToString(source.hash.Sum(nil))
	var listID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO scan_target_ip_lists
			(list_name, version, status, source, source_sha256, record_count,
			 duplicate_count, provenance, confirmed_by)
		VALUES ($1, $2, 'staging', $3, $4, $5, $6, $7, $8)
		RETURNING id
	`, options.ListName, version, bounded(options.Source, 500), hash,
		uniqueCount, rawCount-uniqueCount, bounded(options.Provenance, 2000),
		bounded(options.ConfirmedBy, 200)).Scan(&listID)
	if err != nil {
		return nil, fmt.Errorf("create bulk IP list version: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO scan_target_ip_entries (list_id, ip)
		SELECT $1, ip FROM scan_target_ip_import_stage GROUP BY ip
	`, listID); err != nil {
		return nil, fmt.Errorf("persist bulk IP entries: %w", err)
	}

	// Hold the global lock only for the short activation transition. The
	// potentially large COPY, deduplication and indexed insert are complete.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bulkScanTargetActivationLockKey); err != nil {
		return nil, fmt.Errorf("lock bulk IP activation: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE scan_target_ip_lists
		SET status = 'retired', retired_at = NOW()
		WHERE list_name = $1 AND status = 'active'
	`, options.ListName); err != nil {
		return nil, fmt.Errorf("retire previous bulk IP list version: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE scan_target_ip_lists
		SET status = 'active', activated_at = NOW()
		WHERE id = $1 AND status = 'staging'
	`, listID); err != nil {
		return nil, fmt.Errorf("activate bulk IP list version: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit bulk IP list import: %w", err)
	}
	return &ScanTargetIPListImportResult{
		ID: listID, ListName: options.ListName, Version: version,
		SourceSHA256: hash, RecordCount: uniqueCount,
		DuplicateCount: rawCount - uniqueCount,
	}, nil
}

// ActiveScanTargetIPList identifies the immutable active version selected by a
// scheduler run. The list ID pins subsequent streaming reads to that version.
type ActiveScanTargetIPList struct {
	ID           int64
	ListName     string
	Version      int64
	RecordCount  int64
	SourceSHA256 string
}

func (s *TSDBStore) GetActiveScanTargetIPList(ctx context.Context, listName string) (*ActiveScanTargetIPList, error) {
	var list ActiveScanTargetIPList
	err := s.pool.QueryRow(ctx, `
		SELECT id, list_name, version, record_count, source_sha256
		FROM scan_target_ip_lists
		WHERE list_name = $1 AND status = 'active'
	`, strings.TrimSpace(listName)).Scan(
		&list.ID, &list.ListName, &list.Version, &list.RecordCount, &list.SourceSHA256,
	)
	if err != nil {
		return nil, fmt.Errorf("load active bulk IP list %q: %w", listName, err)
	}
	return &list, nil
}

// ForEachScanTargetIP streams one immutable list version in deterministic IP
// order. The callback must not retain the supplied string beyond the call.
func (s *TSDBStore) ForEachScanTargetIP(ctx context.Context, listID int64, visit func(string) error) error {
	rows, err := s.pool.Query(ctx, `
		SELECT host(ip) FROM scan_target_ip_entries
		WHERE list_id = $1 ORDER BY ip
	`, listID)
	if err != nil {
		return fmt.Errorf("query bulk IP list %d: %w", listID, err)
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return fmt.Errorf("scan bulk IP list %d: %w", listID, err)
		}
		if err := visit(ip); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate bulk IP list %d: %w", listID, err)
	}
	return nil
}

// DeactivateScanTargetIPList removes the active version of a named bulk
// list from authorization without deleting its retained history. A later
// rollback can reactivate any retained version.
func (s *TSDBStore) DeactivateScanTargetIPList(ctx context.Context, listName string) error {
	listName = strings.TrimSpace(listName)
	if listName == "" {
		return fmt.Errorf("list name is required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bulk IP list deactivation: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, listName); err != nil {
		return fmt.Errorf("lock bulk IP list deactivation: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bulkScanTargetActivationLockKey); err != nil {
		return fmt.Errorf("lock bulk IP list authorization: %w", err)
	}
	result, err := tx.Exec(ctx, `
		UPDATE scan_target_ip_lists
		SET status = 'retired', retired_at = NOW()
		WHERE list_name = $1 AND status = 'active'
	`, listName)
	if err != nil {
		return fmt.Errorf("deactivate bulk IP list %q: %w", listName, err)
	}
	if result.RowsAffected() != 1 {
		return fmt.Errorf("bulk IP list %q has no active version", listName)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit bulk IP list deactivation: %w", err)
	}
	return nil
}

// ActivateScanTargetIPListVersion switches a named list to an already imported
// immutable version. The current version is retained as retired for rollback.
func (s *TSDBStore) ActivateScanTargetIPListVersion(ctx context.Context, listName string, version int64) error {
	listName = strings.TrimSpace(listName)
	if listName == "" || version < 1 {
		return fmt.Errorf("list name and positive version are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bulk IP list rollback: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, listName); err != nil {
		return fmt.Errorf("lock bulk IP list rollback: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bulkScanTargetActivationLockKey); err != nil {
		return fmt.Errorf("lock bulk IP list activation: %w", err)
	}

	var targetID int64
	if err := tx.QueryRow(ctx, `
		SELECT id FROM scan_target_ip_lists
		WHERE list_name = $1 AND version = $2 AND status = 'retired'
	`, listName, version).Scan(&targetID); err != nil {
		return fmt.Errorf("find retired bulk IP list %q version %d: %w", listName, version, err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE scan_target_ip_lists
		SET status = 'retired', retired_at = NOW()
		WHERE list_name = $1 AND status = 'active'
	`, listName); err != nil {
		return fmt.Errorf("retire current bulk IP list version: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE scan_target_ip_lists
		SET status = 'active', activated_at = NOW(), retired_at = NULL
		WHERE id = $1
	`, targetID); err != nil {
		return fmt.Errorf("activate rollback bulk IP list version: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit bulk IP list rollback: %w", err)
	}
	return nil
}

// ScanTargetIPListVersion is one immutable import, active or retained for rollback.
type ScanTargetIPListVersion struct {
	ID             int64
	ListName       string
	Version        int64
	Status         string
	RecordCount    int64
	DuplicateCount int64
	SourceSHA256   string
	Source         string
	Provenance     string
	ConfirmedBy    string
	CreatedAt      time.Time
	ActivatedAt    *time.Time
	RetiredAt      *time.Time
}

func (s *TSDBStore) ListScanTargetIPListVersions(ctx context.Context, listName string) ([]ScanTargetIPListVersion, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, list_name, version, status, record_count, duplicate_count,
		       source_sha256, source, provenance, confirmed_by,
		       created_at, activated_at, retired_at
		FROM scan_target_ip_lists
		WHERE ($1 = '' OR list_name = $1)
		ORDER BY list_name, version DESC
	`, strings.TrimSpace(listName))
	if err != nil {
		return nil, fmt.Errorf("list bulk IP target versions: %w", err)
	}
	defer rows.Close()
	var versions []ScanTargetIPListVersion
	for rows.Next() {
		var item ScanTargetIPListVersion
		if err := rows.Scan(&item.ID, &item.ListName, &item.Version, &item.Status,
			&item.RecordCount, &item.DuplicateCount, &item.SourceSHA256,
			&item.Source, &item.Provenance, &item.ConfirmedBy,
			&item.CreatedAt, &item.ActivatedAt, &item.RetiredAt); err != nil {
			return nil, fmt.Errorf("scan bulk IP target version: %w", err)
		}
		versions = append(versions, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bulk IP target versions: %w", err)
	}
	return versions, nil
}
