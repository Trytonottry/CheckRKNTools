package dataset

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStripDomainPort(t *testing.T) {
	cases := []struct {
		in   string
		want string
		err  bool
	}{
		{"yandex.ru:443", "yandex.ru", false},
		{"example.com:80", "example.com", false},
		{"plain-domain.com", "plain-domain.com", false},
		{"# comment line", "# comment line", false},
		{"host:notaport", "host:notaport", false}, // not numeric port → passthrough
		{"host:", "", true},                       // empty port → error
	}
	for _, c := range cases {
		got, err := stripDomainPort(c.in)
		if c.err {
			if err == nil {
				t.Fatalf("%q: expected error, got %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%q: unexpected error %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestImportSnapshotWithTransform(t *testing.T) {
	input := `yandex.ru:443
example.com:80
bad!!:999
`
	meta := SnapshotMeta{
		SourceID:      "test/kort",
		License:       "MIT",
		RetrievalTime: "2026-12-16T00:00:00Z",
		Transform:     stripDomainPort,
	}
	res, err := ImportSnapshot(strings.NewReader(input), meta)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 2 {
		t.Fatalf("records = %d, want 2 (bad!!:999 must be an error)", len(res.Records))
	}
	for _, r := range res.Records {
		if r.Kind != KindDomain {
			t.Fatalf("record kind = %s, want domain", r.Kind)
		}
	}
	if res.Records[0].Value != "yandex.ru" || res.Records[1].Value != "example.com" {
		t.Fatalf("values = %+v", res.Records)
	}
	// SourceValue preserves the ORIGINAL upstream line.
	if res.Records[0].SourceValue != "yandex.ru:443" {
		t.Fatalf("SourceValue = %q, want original line", res.Records[0].SourceValue)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %+v, want 1", res.Errors)
	}
}

func TestVerifiedSourcesRegistry(t *testing.T) {
	srcs := VerifiedSources()
	if len(srcs) < 2 {
		t.Fatalf("expected at least 2 verified sources, got %d", len(srcs))
	}
	for _, s := range srcs {
		if s.ID == "" || s.Repo == "" || s.Commit == "" || s.License == "" {
			t.Fatalf("source %q missing required provenance field: %+v", s.ID, s)
		}
		if len(s.Files) == 0 {
			t.Fatalf("source %q has no files", s.ID)
		}
		for _, f := range s.Files {
			u := s.RawURL(f)
			if !strings.Contains(u, s.Commit) || !strings.HasSuffix(u, f.Path) {
				t.Fatalf("bad raw URL for %s/%s: %s", s.ID, f.Path, u)
			}
		}
	}
	hx, ok := FindSource("hxehex/russia-mobile-internet-whitelist")
	if !ok {
		t.Fatal("hxehex source not found")
	}
	if len(hx.Files) != 3 {
		t.Fatalf("hxehex files = %d, want 3", len(hx.Files))
	}
	if _, ok := FindSource("nonexistent/source"); ok {
		t.Fatal("FindSource should return false for unknown id")
	}
}

func TestFetchSourceFile(t *testing.T) {
	body := "203.0.113.10\nExample.COM\n203.0.113.10\nbad!!\n"
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		fmt.Fprint(w, body)
	}))
	defer srv.Close()

	old := rawBaseURL
	rawBaseURL = srv.URL
	defer func() { rawBaseURL = old }()

	src := Source{
		ID: "test/src", Repo: "https://github.com/test/src",
		Commit: "abc123", License: "MIT", DeclaredAt: "2026-12-16",
		Files: []SourceFile{{Path: "list.txt"}},
	}
	res, err := FetchSourceFile(srv.Client(), src, src.Files[0], time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	wantPath := "/test/src/abc123/list.txt"
	if gotPath != wantPath {
		t.Fatalf("fetch path = %q, want %q", gotPath, wantPath)
	}
	if res.Manifest.SourceID != "test/src" || res.Manifest.SourceCommit != "abc123" ||
		res.Manifest.SourcePath != "list.txt" || res.Manifest.License != "MIT" ||
		res.Manifest.SourceDeclaredAt != "2026-12-16" {
		t.Fatalf("manifest provenance wrong: %+v", res.Manifest)
	}
	if res.Manifest.RecordCount != 2 || res.Manifest.DuplicateCount != 1 ||
		len(res.Errors) != 1 {
		t.Fatalf("counts wrong: %+v errors=%+v", res.Manifest, res.Errors)
	}
	if res.Manifest.RetrievalTime != "2026-12-16T12:00:00Z" {
		t.Fatalf("retrieval time = %q", res.Manifest.RetrievalTime)
	}
}
