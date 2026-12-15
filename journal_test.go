package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestJournalResumesAfterTruncatedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "job.jsonl")
	_, j, err := openJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.append(ProbeResult{IP: "1.1.1.1", Port: 443}); err != nil {
		t.Fatal(err)
	}
	if _, err := j.file.WriteString(`{"ip":"8.8.`); err != nil {
		t.Fatal(err)
	}
	if err := j.close(); err != nil {
		t.Fatal(err)
	}

	stored, j, err := openJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	done, pending := pendingJobs([]probeJob{{"1.1.1.1", 443}, {"8.8.8.8", 443}}, stored)
	if len(done) != 1 || len(pending) != 1 || pending[0].ip != "8.8.8.8" {
		t.Fatalf("done=%v pending=%v", done, pending)
	}
	if err := j.append(ProbeResult{IP: "8.8.8.8", Port: 443}); err != nil {
		t.Fatal(err)
	}
	j.close()
	if stored, j, err = openJournal(path); err != nil || len(stored) != 2 {
		t.Fatalf("stored=%v err=%v", stored, err)
	}
	j.close()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("journal must be private: %v %v", info, err)
	}
}
