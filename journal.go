package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
)

// methodologyVersion identifies how observations and verdicts were produced.
// Change it whenever probe logic or verdict rules change.
const methodologyVersion = "methodology-v2"

// journal is an append-only JSONL file of finished probes, so an interrupted
// run can continue without measuring the same targets again.
type journal struct{ file *os.File }

func probeKey(ip string, port int) string { return net.JoinHostPort(ip, strconv.Itoa(port)) }

// openJournal returns the results already stored in path. A line truncated by
// a crash is dropped.
func openJournal(path string) ([]ProbeResult, *journal, error) {
	var done []ProbeResult
	if file, err := os.Open(path); err == nil {
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		for scanner.Scan() {
			var r ProbeResult
			if json.Unmarshal(scanner.Bytes(), &r) == nil && r.IP != "" && r.Port > 0 {
				done = append(done, r)
			}
		}
		err = scanner.Err()
		file.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("read journal: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, nil, fmt.Errorf("open journal: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".journal-*.tmp")
	if err != nil {
		return nil, nil, fmt.Errorf("create journal: %w", err)
	}
	j := &journal{file: tmp}
	for _, r := range done {
		if err := j.append(r); err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return nil, nil, err
		}
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, nil, fmt.Errorf("replace journal: %w", err)
	}
	return done, j, nil
}

func (j *journal) append(r ProbeResult) error {
	line, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("encode journal line: %w", err)
	}
	if _, err := j.file.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write journal: %w", err)
	}
	return nil
}

func (j *journal) close() error { return j.file.Close() }

// pendingJobs splits a run into stored results and probes still to be made.
func pendingJobs(jobs []probeJob, stored []ProbeResult) (done []ProbeResult, pending []probeJob) {
	byKey := make(map[string]ProbeResult, len(stored))
	for _, r := range stored {
		byKey[probeKey(r.IP, r.Port)] = r
	}
	for _, job := range jobs {
		if r, ok := byKey[probeKey(job.ip, job.port)]; ok {
			done = append(done, r)
		} else {
			pending = append(pending, job)
		}
	}
	return done, pending
}
