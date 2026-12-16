package dataset

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Source describes one verified upstream dataset repository. Every file is
// fetched at the pinned Commit SHA — never a floating branch — so imports are
// reproducible. License must be confirmed before adding a source; unknown or
// unverified licenses are not allowed.
type Source struct {
	// ID is the stable identifier stored in dataset_snapshots.source_id,
	// e.g. "hxehex/russia-mobile-internet-whitelist".
	ID string
	// Repo is the repository URL for provenance.
	Repo string
	// Commit is the pinned upstream revision (full or short SHA).
	Commit string
	// License is the SPDX-style license of the source material.
	License string
	// DeclaredAt is the source-declared snapshot date, if known.
	DeclaredAt string
	// Files lists the dataset files inside the repository. SourcePath on the
	// manifest is set per file; source_id stays the repository ID.
	Files []SourceFile
}

// SourceFile is one importable file inside a Source.
type SourceFile struct {
	// Path is the path inside the repository, e.g. "ipwhitelist.txt".
	Path string
	// Transform optionally rewrites a raw line before normalization. It must
	// return the effective line fed to NormalizeRecord. Returning an error
	// records the line as an import error. nil means identity.
	Transform func(raw string) (string, error)
}

// rawBaseURL is the base for pinned raw-content downloads. It is a variable
// so tests can point FetchSourceFile at a local server.
var rawBaseURL = "https://raw.githubusercontent.com"

// RawURL returns the pinned raw-content URL for a file in this source.
func (s Source) RawURL(f SourceFile) string {
	return fmt.Sprintf("%s/%s/%s/%s",
		rawBaseURL, strings.TrimPrefix(s.Repo, "https://github.com/"), s.Commit, f.Path)
}

// VerifiedSources returns the registry of upstream datasets verified for
// ingestion. Each entry was checked against the live repository; update the
// pinned Commit when deliberately refreshing.
func VerifiedSources() []Source {
	return []Source{
		{
			ID:      "hxehex/russia-mobile-internet-whitelist",
			Repo:    "https://github.com/hxehex/russia-mobile-internet-whitelist",
			Commit:  "fad3653ebd4b212643774a4d10af3eb33838e4ff",
			License: "MIT",
			// Upstream last commit 2026-07-24; treat as a dated snapshot.
			DeclaredAt: "2026-07-24",
			Files: []SourceFile{
				{Path: "whitelist.txt"},
				{Path: "ipwhitelist.txt"},
				{Path: "cidrwhitelist.txt"},
			},
		},
		{
			ID:      "kort0881/russia-whitelist",
			Repo:    "https://github.com/kort0881/russia-whitelist",
			Commit:  "f15daf16cd39488d1b47c1c733d1975b6fdae409",
			License: "MIT",
			// Hand-maintained domain list with "domain:port" entries.
			DeclaredAt: "2026-12-16",
			Files: []SourceFile{
				{Path: "whitelist.txt", Transform: stripDomainPort},
			},
		},
	}
}

// SourceFileRef pairs a Source with one of its files for iteration.
type SourceFileRef struct {
	Source Source
	File   SourceFile
}

// FindSource returns the registered source by ID.
func FindSource(id string) (Source, bool) {
	for _, s := range VerifiedSources() {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

// stripDomainPort adapts the kort0881 whitelist.txt "domain:port" format:
// the port suffix is dropped before domain normalization. Lines without a
// numeric :port suffix pass through unchanged; malformed ports are errors.
func stripDomainPort(raw string) (string, error) {
	line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
	if line == "" {
		return raw, nil
	}
	host, port, found := strings.Cut(line, ":")
	if !found {
		return raw, nil
	}
	if port == "" {
		return "", fmt.Errorf("empty port in %q", line)
	}
	for _, r := range port {
		if r < '0' || r > '9' {
			return raw, nil // not a domain:port line; let NormalizeRecord judge it
		}
	}
	return host, nil
}

// FetchSourceFile downloads one pinned file and imports it. retrievalTime is
// stamped once per call. The returned ImportResult carries full provenance.
func FetchSourceFile(client *http.Client, src Source, f SourceFile, retrievalTime time.Time) (*ImportResult, error) {
	if client == nil {
		client = &http.Client{Timeout: 120 * time.Second}
	}
	url := src.RawURL(f)
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: HTTP %d", url, resp.StatusCode)
	}
	meta := SnapshotMeta{
		SourceID:         src.ID,
		SourceRepo:       src.Repo,
		SourceCommit:     src.Commit,
		SourcePath:       f.Path,
		RetrievalTime:    retrievalTime.UTC().Format(time.RFC3339),
		SourceDeclaredAt: src.DeclaredAt,
		License:          src.License,
		Transform:        f.Transform,
	}
	return ImportSnapshot(resp.Body, meta)
}
