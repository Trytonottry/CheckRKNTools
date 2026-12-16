package dataset

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

// Manifest describes one deterministic import run over a pinned raw snapshot.
// It is the audit trail required by Stage 2: source identity, provenance and
// a checksum that lets a re-import be verified record-by-record.
type Manifest struct {
	SourceID          string `json:"source_id"`
	SourceRepo        string `json:"source_repo"`
	SourceCommit      string `json:"source_commit,omitempty"`
	SourcePath        string `json:"source_path,omitempty"`
	RetrievalTime     string `json:"retrieval_time"`
	SourceDeclaredAt  string `json:"source_declared_at,omitempty"`
	License           string `json:"license"`
	RawSHA256         string `json:"raw_sha256"`
	SnapshotSHA256    string `json:"snapshot_sha256"`
	LineCount         int    `json:"line_count"`
	RecordCount       int    `json:"record_count"`
	DomainCount       int    `json:"domain_count"`
	IPCount           int    `json:"ip_count"`
	CIDRCount         int    `json:"cidr_count"`
	DuplicateCount    int    `json:"duplicate_count"`
	ErrorCount        int    `json:"error_count"`
	NormalizedRecords int    `json:"normalized_records"`
}

// ImportError records a single unparseable input line. Raw records are kept
// so nothing is silently discarded.
type ImportError struct {
	Line    int    `json:"line"`
	Raw     string `json:"raw"`
	Message string `json:"message"`
}

// ImportResult is the complete outcome of importing one snapshot.
type ImportResult struct {
	Manifest         Manifest
	Records          []Record
	Errors           []ImportError
	NormalizedSHA256 string
}

// ImportSnapshot parses a dataset snapshot reader. It normalizes every
// non-blank line, deduplicates on canonical (kind, value) keeping the first
// occurrence's provenance, and reports all malformed lines.
func ImportSnapshot(r io.Reader, meta SnapshotMeta) (*ImportResult, error) {
	if r == nil {
		return nil, fmt.Errorf("snapshot reader is nil")
	}
	if meta.SourceID == "" {
		return nil, fmt.Errorf("source_id is required")
	}
	if meta.License == "" {
		return nil, fmt.Errorf("license is required: dataset provenance must record the license")
	}
	if meta.RetrievalTime == "" {
		return nil, fmt.Errorf("retrieval_time is required")
	}

	hash := sha256.New()
	tee := io.TeeReader(r, hash)
	scanner := bufio.NewScanner(tee)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	result := &ImportResult{Manifest: Manifest{
		SourceID:         meta.SourceID,
		SourceRepo:       meta.SourceRepo,
		SourceCommit:     meta.SourceCommit,
		SourcePath:       meta.SourcePath,
		RetrievalTime:    meta.RetrievalTime,
		SourceDeclaredAt: meta.SourceDeclaredAt,
		License:          meta.License,
	}}

	seen := make(map[string]int)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		raw := scanner.Text()
		effective := raw
		if meta.Transform != nil {
			var terr error
			effective, terr = meta.Transform(raw)
			if terr != nil {
				result.Errors = append(result.Errors, ImportError{
					Line: lineNo, Raw: raw, Message: terr.Error(),
				})
				continue
			}
		}
		rec, err := NormalizeRecord(effective)
		if err != nil {
			result.Errors = append(result.Errors, ImportError{
				Line: lineNo, Raw: raw, Message: err.Error(),
			})
			continue
		}
		if rec == nil {
			continue
		}
		if meta.Transform != nil {
			// Preserve the original upstream line, not the adapter output.
			rec.SourceValue = raw
		}
		rec.SourceLine = lineNo
		key := string(rec.Kind) + "\x00" + rec.Value
		if _, dup := seen[key]; dup {
			result.Manifest.DuplicateCount++
			continue
		}
		seen[key] = lineNo
		result.Records = append(result.Records, *rec)
		result.Manifest.RecordCount++
		switch rec.Kind {
		case KindDomain:
			result.Manifest.DomainCount++
		case KindIP:
			result.Manifest.IPCount++
		case KindCIDR:
			result.Manifest.CIDRCount++
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}
	result.Manifest.RawSHA256 = hex.EncodeToString(hash.Sum(nil))
	result.Manifest.LineCount = len(result.Records) + result.Manifest.DuplicateCount + len(result.Errors)
	result.Manifest.ErrorCount = len(result.Errors)

	norm := sha256.New()
	for _, rec := range result.Records {
		fmt.Fprintf(norm, "%s\x00%s\x00%d\x00%s\n", rec.Kind, rec.Value, rec.SourceLine, rec.SourceValue)
	}
	result.NormalizedSHA256 = hex.EncodeToString(norm.Sum(nil))
	result.Manifest.SnapshotSHA256 = result.NormalizedSHA256
	result.Manifest.NormalizedRecords = len(result.Records)
	return result, nil
}

// SnapshotMeta carries the provenance fields required for every import.
type SnapshotMeta struct {
	SourceID         string // stable source registry identifier, e.g. "hxehex/russia-mobile-internet-whitelist"
	SourceRepo       string // repository URL
	SourceCommit     string // pinned upstream revision (commit SHA)
	SourcePath       string // path inside the repository
	RetrievalTime    string // RFC3339 time the snapshot was fetched
	SourceDeclaredAt string // date declared by the upstream, if any
	License          string // license of the source material
	// Transform optionally rewrites a raw line before normalization (used by
	// source adapters for non-standard formats). The original raw line is
	// still preserved in Record.SourceValue. nil means identity.
	Transform func(raw string) (string, error)
}

// ValidateRecordKinds returns the count of records for each kind — used by
// callers that need per-kind summaries without re-scanning.
func (r *ImportResult) ValidateRecordKinds() error {
	for _, rec := range r.Records {
		switch rec.Kind {
		case KindIP, KindCIDR, KindDomain:
		default:
			return fmt.Errorf("record %d has unknown kind %q", rec.SourceLine, rec.Kind)
		}
	}
	return nil
}
