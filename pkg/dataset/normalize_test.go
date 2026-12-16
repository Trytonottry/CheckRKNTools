package dataset

import (
	"strings"
	"testing"
)

func TestNormalizeRecordKinds(t *testing.T) {
	cases := []struct {
		in    string
		kind  RecordKind
		value string
	}{
		{"203.0.113.10", KindIP, "203.0.113.10"},
		{" 203.0.113.10 # comment", KindIP, "203.0.113.10"},
		{"2001:db8::1", KindIP, "2001:db8::1"},
		{"203.0.113.0/24", KindCIDR, "203.0.113.0/24"},
		{"2001:db8::/32", KindCIDR, "2001:db8::/32"},
		{"Example.COM.", KindDomain, "example.com"},
		{"sub.domain.example", KindDomain, "sub.domain.example"},
	}
	for _, c := range cases {
		rec, err := NormalizeRecord(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if rec == nil {
			t.Fatalf("%q: expected record, got nil", c.in)
		}
		if rec.Kind != c.kind || rec.Value != c.value {
			t.Fatalf("%q: got %s %q, want %s %q", c.in, rec.Kind, rec.Value, c.kind, c.value)
		}
	}
}

func TestNormalizeRecordSkipsBlankAndComments(t *testing.T) {
	for _, in := range []string{"", "   ", "# just a comment"} {
		rec, err := NormalizeRecord(in)
		if err != nil || rec != nil {
			t.Fatalf("%q: got rec=%v err=%v, want nil,nil", in, rec, err)
		}
	}
}

func TestNormalizeRecordRejectsMalformed(t *testing.T) {
	for _, in := range []string{"999.1.2.3", "203.0.113.0/33", "not a domain!!", "-bad-.com"} {
		if _, err := NormalizeRecord(in); err == nil {
			t.Fatalf("%q: expected error", in)
		}
	}
}

func TestParsePortList(t *testing.T) {
	ports, err := ParsePortList("443, 80,443")
	if err == nil {
		t.Fatal("expected duplicate port error")
	}
	ports, err = ParsePortList("443,80, 8080")
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 3 || ports[0] != 443 || ports[2] != 8080 {
		t.Fatalf("ports = %v", ports)
	}
	if _, err := ParsePortList("0"); err == nil {
		t.Fatal("expected error for port 0")
	}
	if _, err := ParsePortList(""); err != nil {
		t.Fatal(err)
	}
}

func TestIsPublicIP(t *testing.T) {
	if IsPublicIP(nil) {
		t.Fatal("nil is not public")
	}
}

func TestImportSnapshotDeterministicAndDedup(t *testing.T) {
	input := `203.0.113.10
203.0.113.10
2001:db8::1
Example.COM
bad record!!
`
	meta := SnapshotMeta{
		SourceID:      "test/source",
		SourceRepo:    "https://example.com/repo",
		SourceCommit:  "abc123",
		SourcePath:    "data/list.txt",
		RetrievalTime: "2026-12-16T00:00:00Z",
		License:       "MIT",
	}
	first, err := ImportSnapshot(strings.NewReader(input), meta)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ImportSnapshot(strings.NewReader(input), meta)
	if err != nil {
		t.Fatal(err)
	}
	if first.NormalizedSHA256 != second.NormalizedSHA256 {
		t.Fatal("re-import produced different checksum")
	}
	if first.Manifest.RecordCount != 3 {
		t.Fatalf("records = %d, want 3", first.Manifest.RecordCount)
	}
	if first.Manifest.DuplicateCount != 1 {
		t.Fatalf("duplicates = %d, want 1", first.Manifest.DuplicateCount)
	}
	if first.Manifest.ErrorCount != 1 {
		t.Fatalf("errors = %d, want 1", first.Manifest.ErrorCount)
	}
	if len(first.Errors) != 1 || first.Errors[0].Line != 5 {
		t.Fatalf("errors = %+v", first.Errors)
	}
	if first.Manifest.IPCount != 2 || first.Manifest.DomainCount != 1 {
		t.Fatalf("manifest counts = %+v", first.Manifest)
	}
	if err := first.ValidateRecordKinds(); err != nil {
		t.Fatal(err)
	}
}

func TestImportSnapshotRequiresProvenance(t *testing.T) {
	if _, err := ImportSnapshot(strings.NewReader("1.2.3.4"), SnapshotMeta{}); err == nil {
		t.Fatal("expected error for missing metadata")
	}
	meta := SnapshotMeta{SourceID: "s", RetrievalTime: "t"}
	if _, err := ImportSnapshot(strings.NewReader("1.2.3.4"), meta); err == nil {
		t.Fatal("expected error when license is missing")
	}
}
