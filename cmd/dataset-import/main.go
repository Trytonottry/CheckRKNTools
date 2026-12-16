package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ip_checker/pkg/dataset"
	"ip_checker/pkg/db"
)

// dataset-import is the Stage 2 ingestion entry point. It downloads or reads
// a pinned snapshot, normalizes it, writes records + manifest + errors to an
// output directory, and optionally persists the snapshot to PostgreSQL when
// -db is given (DB_URL env or flag). File output is always produced; -db adds
// database storage on top.
func main() {
	var (
		sourceID    = flag.String("source", "", "stable source id, e.g. hxehex/russia-mobile-internet-whitelist")
		repo        = flag.String("repo", "", "upstream repository URL")
		commit      = flag.String("commit", "", "pinned upstream commit SHA")
		sourcePath  = flag.String("path", "", "path inside the repository")
		declaredAt  = flag.String("declared-at", "", "source-declared date (optional)")
		licenseName = flag.String("license", "", "license of the source material (required)")
		inputURL    = flag.String("url", "", "http(s) URL to fetch the snapshot from")
		inputFile   = flag.String("file", "", "local snapshot file (alternative to -url)")
		outDir      = flag.String("out", "", "output directory for records/manifest/errors")
		dbURL       = flag.String("db", "", "PostgreSQL connection string; defaults to DB_URL env; empty disables DB storage")
		preset      = flag.String("preset", "", "registered source id (see pkg/dataset VerifiedSources); with -path fetches the pinned file, with -all-files imports every registered file")
		srcPath     = flag.String("path-in-repo", "", "file path inside the preset repository (required with -preset unless -all-files)")
		allFiles    = flag.Bool("all-files", false, "with -preset: import every registered file of the source")
	)
	flag.Parse()

	if *preset != "" {
		runPreset(*preset, *srcPath, *allFiles, *outDir, *dbURL)
		return
	}

	if *sourceID == "" || *licenseName == "" || *outDir == "" {
		fmt.Fprintln(os.Stderr, "required: -source, -license, -out; one of -url or -file; or use -preset")
		os.Exit(2)
	}
	if (*inputURL == "") == (*inputFile == "") {
		fmt.Fprintln(os.Stderr, "exactly one of -url or -file is required")
		os.Exit(2)
	}

	var r io.ReadCloser
	if *inputURL != "" {
		u, perr := url.Parse(*inputURL)
		if perr != nil || (u.Scheme != "https" && u.Scheme != "http") {
			fmt.Fprintf(os.Stderr, "invalid -url: %v\n", perr)
			os.Exit(2)
		}
		client := &http.Client{Timeout: 120 * time.Second}
		resp, derr := client.Get(*inputURL)
		if derr != nil {
			fmt.Fprintf(os.Stderr, "fetch %s: %v\n", *inputURL, derr)
			os.Exit(1)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			fmt.Fprintf(os.Stderr, "fetch %s: HTTP %d\n", *inputURL, resp.StatusCode)
			os.Exit(1)
		}
		r = resp.Body
	} else {
		f, oerr := os.Open(*inputFile)
		if oerr != nil {
			fmt.Fprintf(os.Stderr, "open %s: %v\n", *inputFile, oerr)
			os.Exit(1)
		}
		r = f
	}
	defer r.Close()

	meta := dataset.SnapshotMeta{
		SourceID:         *sourceID,
		SourceRepo:       *repo,
		SourceCommit:     *commit,
		SourcePath:       *sourcePath,
		RetrievalTime:    time.Now().UTC().Format(time.RFC3339),
		SourceDeclaredAt: *declaredAt,
		License:          *licenseName,
	}
	result, ierr := dataset.ImportSnapshot(r, meta)
	if ierr != nil {
		fmt.Fprintf(os.Stderr, "import failed: %v\n", ierr)
		os.Exit(1)
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create output dir: %v\n", err)
		os.Exit(1)
	}
	writeArtifacts(result, *outDir)
	emitResult(result, *outDir, *dbURL)
}

// runPreset imports one or all files of a registered upstream source at its
// pinned commit. Each file becomes its own snapshot under the same source_id
// (distinguished by source_path).
func runPreset(presetID, srcPath string, allFiles bool, outDir, dbURL string) {
	src, ok := dataset.FindSource(presetID)
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown -preset %q; registered sources:\n", presetID)
		for _, s := range dataset.VerifiedSources() {
			fmt.Fprintf(os.Stderr, "  %s (%s @ %s, %s)\n", s.ID, s.Repo, s.Commit, s.License)
		}
		os.Exit(2)
	}
	if outDir == "" {
		fmt.Fprintln(os.Stderr, "-out is required with -preset")
		os.Exit(2)
	}
	files := src.Files
	if !allFiles {
		if srcPath == "" {
			fmt.Fprintln(os.Stderr, "-path-in-repo is required with -preset (or use -all-files)")
			os.Exit(2)
		}
		files = nil
		for _, f := range src.Files {
			if f.Path == srcPath {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			fmt.Fprintf(os.Stderr, "path %q not registered for source %s\n", srcPath, src.ID)
			os.Exit(2)
		}
	}
	client := &http.Client{Timeout: 120 * time.Second}
	failed := false
	for _, f := range files {
		fileOut := outDir
		if len(files) > 1 {
			// keep per-file outputs separate
			fileOut = filepath.Join(outDir, strings.ReplaceAll(f.Path, "/", "_"))
		}
		result, err := dataset.FetchSourceFile(client, src, f, time.Now())
		if err != nil {
			fmt.Fprintf(os.Stderr, "fetch %s/%s: %v\n", src.ID, f.Path, err)
			failed = true
			continue
		}
		if err := os.MkdirAll(fileOut, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "create output dir: %v\n", err)
			os.Exit(1)
		}
		writeArtifacts(result, fileOut)
		emitResult(result, fileOut, dbURL)
	}
	if failed {
		os.Exit(1)
	}
}

// writeArtifacts writes records.tsv/errors.tsv/manifest.json/records.json
// for one import result into dir.
func writeArtifacts(result *dataset.ImportResult, dir string) {
	writeJSON := func(name string, v any) error {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		defer f.Close()
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	writeLines := func(name string, lines []string) error {
		return os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
	var recordLines []string
	for _, rec := range result.Records {
		recordLines = append(recordLines, string(rec.Kind)+"	"+rec.Value)
	}
	var errorLines []string
	for _, e := range result.Errors {
		errorLines = append(errorLines, fmt.Sprintf("%d	%s	%s", e.Line, e.Raw, e.Message))
	}
	steps := []struct {
		name string
		fn   func() error
	}{
		{"records.tsv", func() error { return writeLines("records.tsv", recordLines) }},
		{"errors.tsv", func() error { return writeLines("errors.tsv", errorLines) }},
		{"manifest.json", func() error { return writeJSON("manifest.json", result.Manifest) }},
		{"records.json", func() error { return writeJSON("records.json", result.Records) }},
	}
	for _, s := range steps {
		if err := s.fn(); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", s.name, err)
			os.Exit(1)
		}
	}
	fmt.Printf("imported %d records (%d ip, %d cidr, %d domain), %d duplicates, %d errors\n",
		result.Manifest.RecordCount, result.Manifest.IPCount,
		result.Manifest.CIDRCount, result.Manifest.DomainCount,
		result.Manifest.DuplicateCount, result.Manifest.ErrorCount)
	fmt.Printf("snapshot sha256: %s\nraw sha256: %s\nsource: %s/%s @ %s\n",
		result.NormalizedSHA256, result.Manifest.RawSHA256,
		result.Manifest.SourceID, result.Manifest.SourcePath, result.Manifest.SourceCommit)
}

// emitResult prints the summary and optionally persists to PostgreSQL.
func emitResult(result *dataset.ImportResult, outDir, dbURL string) {
	dbTarget := strings.TrimSpace(dbURL)
	if dbTarget == "" {
		dbTarget = strings.TrimSpace(os.Getenv("DB_URL"))
	}
	if dbTarget == "" {
		fmt.Println("db storage: disabled (no -db or DB_URL)")
		return
	}
	store, err := db.NewTSDBStore(dbTarget)
	if err != nil {
		fmt.Fprintf(os.Stderr, "database connect failed: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	snap, created, err := store.ImportDatasetSnapshot(ctx, result)
	if err != nil {
		fmt.Fprintf(os.Stderr, "database import failed: %v\n", err)
		os.Exit(1)
	}
	state := "created"
	if !created {
		state = "already present (idempotent)"
	}
	fmt.Printf("db snapshot id=%d %s records=%d errors=%d\n",
		snap.ID, state, snap.RecordCount, snap.ErrorCount)
}
