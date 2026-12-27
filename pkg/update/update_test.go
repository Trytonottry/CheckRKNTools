package update

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeArchive(t *testing.T, members map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, data := range members {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestVerifyChecksum(t *testing.T) {
	archive := makeArchive(t, map[string][]byte{"release/checkrkn-agent": []byte("binary")})
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	checks := filepath.Join(t.TempDir(), "SHA256SUMS")
	if err := os.WriteFile(checks, []byte(hex.EncodeToString(sum[:])+"  archive.tar.gz\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksum(checks, "archive.tar.gz", archive); err != nil {
		t.Fatalf("valid checksum rejected: %v", err)
	}
	if err := verifyChecksum(checks, "other.tar.gz", archive); err == nil {
		t.Fatal("missing checksum entry accepted")
	}
	if err := os.WriteFile(checks, []byte(hex.EncodeToString(sum[:])+"  archive.tar.gz\n"+hex.EncodeToString(sum[:])+"  archive.tar.gz\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksum(checks, "archive.tar.gz", archive); err == nil {
		t.Fatal("duplicate checksum entry accepted")
	}
}

func TestStageArchiveRequiresExactBinarySet(t *testing.T) {
	dir := t.TempDir()
	agent := filepath.Join(dir, "checkrkn-agent")
	scanner := filepath.Join(dir, "ip_checker")
	archive := makeArchive(t, map[string][]byte{"release/checkrkn-agent":            []byte("agent"), "release/ip_checker": []byte("scanner")})
	staged, err := stageArchive(archive, []Binary{{AssetName: "checkrkn-agent", Path: agent}, {AssetName: "ip_checker", Path: scanner}})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(staged)
	if len(staged) != 2 {
		t.Fatalf("staged %d binaries, want 2", len(staged))
	}
	for _, path := range staged {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0755 {
			t.Fatalf("staged mode=%o, want 0755", info.Mode().Perm())
		}
	}
}

func TestStageArchiveRejectsUnexpectedAndUnsafeMembers(t *testing.T) {
	for _, name := range []string{"release/other", "../checkrkn-agent", "/release/checkrkn-agent", "release/nested/checkrkn-agent"} {
		t.Run(name, func(t *testing.T) {
			archive := makeArchive(t, map[string][]byte{name: []byte("x")})
			_, err := stageArchive(archive, []Binary{{AssetName: "checkrkn-agent", Path: filepath.Join(t.TempDir(), "checkrkn-agent")}})
			if err == nil {
				t.Fatalf("unsafe/unexpected member %q accepted", name)
			}
		})
	}
}

func TestCopyFilePreservesModeAndContents(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "state.json")
	dst := filepath.Join(dir, "backup", "state.json")
	if err := os.WriteFile(src, []byte("secret-state"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "secret-state" {
		t.Fatalf("copied contents=%q", got)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode=%o, want 0600", info.Mode().Perm())
	}
}

func TestSanitizeDatabaseURLRemovesPasswordFromArguments(t *testing.T) {
	safe, password, err := sanitizeDatabaseURL("postgres://checkrkn:secret@example.invalid:5432/checkrkn?sslmode=require")
	if err != nil {
		t.Fatal(err)
	}
	if password != "secret" {
		t.Fatalf("password=%q", password)
	}
	if safe == "" || contains(safe, "secret") {
		t.Fatalf("sanitized URL still contains password: %q", safe)
	}
}

func TestSanitizeDatabaseURLRejectsNonURI(t *testing.T) {
	if _, _, err := sanitizeDatabaseURL("host=localhost user=checkrkn password=secret dbname=checkrkn"); err == nil {
		t.Fatal("keyword/value DSN accepted even though credentials cannot be safely removed")
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		current, latest string
		want            int
	}{
		{"0.3.5", "0.3.6", -1},
		{"0.4.0", "0.3.6", 1},
		{"0.3.6", "0.3.6", 0},
	}
	for _, test := range tests {
		got, err := compareVersions(test.current, test.latest)
		if err != nil {
			t.Fatalf("%s vs %s: %v", test.current, test.latest, err)
		}
		if got != test.want {
			t.Errorf("%s vs %s: got %d want %d", test.current, test.latest, got, test.want)
		}
	}
	if _, err := compareVersions("dev", "0.3.6"); err == nil {
		t.Fatal("non-semver version accepted")
	}
}

func TestStageArchiveIgnoresKnownSupportFiles(t *testing.T) {
	dir := t.TempDir()
	agent := filepath.Join(dir, "checkrkn-agent")
	scanner := filepath.Join(dir, "ip_checker")
	archive := makeArchive(t, map[string][]byte{
		"release/checkrkn-agent": []byte("agent"),
		"release/ip_checker":                []byte("scanner"),
		"release/README.md":                 []byte("documentation"),
		"release/LICENSE":                   []byte("license"),
		"release/agent-config.example.yaml": []byte("agent: {}"),
		"release/checkrkn-agent.service":    []byte("[Service]"),
	})
	staged, err := stageArchive(archive, []Binary{
		{AssetName: "checkrkn-agent", Path: agent},
		{AssetName: "ip_checker", Path: scanner},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(staged)
	if len(staged) != 2 {
		t.Fatalf("staged %d binaries, want exactly 2", len(staged))
	}
}
