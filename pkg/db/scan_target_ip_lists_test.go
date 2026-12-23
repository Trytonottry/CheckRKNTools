package db

import (
	"bufio"
	"crypto/sha256"
	"strings"
	"testing"
)

func TestScanTargetIPCopySourceStreamsCanonicalPublicIPs(t *testing.T) {
	source := &scanTargetIPCopySource{
		scanner: bufio.NewScanner(strings.NewReader("8.8.8.8\n\n# comment\n2001:4860:4860::8888\n")),
		hash: sha256.New(),
	}
	var got []string
	for source.Next() {
		values, err := source.Values()
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, values[0].(string))
	}
	if err := source.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "8.8.8.8" || got[1] != "2001:4860:4860::8888" {
		t.Fatalf("unexpected streamed IPs: %#v", got)
	}
}

func TestScanTargetIPCopySourceRejectsNonPublicAddresses(t *testing.T) {
	for _, raw := range []string{
		"192.168.1.1", "127.0.0.1", "169.254.1.1",
		"224.0.0.1", "0.0.0.0", "not-an-ip",
	} {
		t.Run(raw, func(t *testing.T) {
			source := &scanTargetIPCopySource{
				scanner: bufio.NewScanner(strings.NewReader(raw + "\n")),
				hash: sha256.New(),
			}
			if source.Next() {
				t.Fatalf("expected %q to be rejected", raw)
			}
			if source.Err() == nil {
				t.Fatalf("expected validation error for %q", raw)
			}
		})
	}
}

func TestScanTargetIPCopySourceHashNormalizesLineEndings(t *testing.T) {
	readHash := func(input string) string {
		source := &scanTargetIPCopySource{
			scanner: bufio.NewScanner(strings.NewReader(input)),
			hash: sha256.New(),
		}
		for source.Next() {
		}
		if err := source.Err(); err != nil {
			t.Fatal(err)
		}
		return string(source.hash.Sum(nil))
	}
	if readHash("8.8.8.8\n") != readHash("8.8.8.8\r\n") {
		t.Fatal("expected normalized hash to ignore CRLF vs LF")
	}
}
