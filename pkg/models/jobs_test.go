package models

import (
	"strings"
	"testing"
)

func validJobSpec() ScanJobSpec {
	return ScanJobSpec{
		Profile: "quick", Targets: []string{"8.8.8.8", "1.1.1.1"},
		Ports: []int{443}, Timeout: "3s", Workers: 10,
		ThrottleSamples: 5, ThrottleInterval: "50ms", RunTimeout: "5m",
	}
}

func TestScanJobSpecValidateAcceptsPublicIPTargets(t *testing.T) {
	if err := validJobSpec().Validate(); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}
}

func TestScanJobSpecValidateRejectsUnsafeTargets(t *testing.T) {
	for _, target := range []string{"127.0.0.1", "192.168.1.1", "169.254.1.1", "224.0.0.1", "not-an-ip"} {
		spec := validJobSpec()
		spec.Targets = []string{target}
		if err := spec.Validate(); err == nil {
			t.Errorf("target %q should be rejected", target)
		}
	}
}

func TestScanJobSpecValidateRejectsExcessiveWork(t *testing.T) {
	spec := validJobSpec()
	spec.Workers = 257
	if err := spec.Validate(); err == nil || !strings.Contains(err.Error(), "workers") {
		t.Fatalf("expected workers validation error, got %v", err)
	}
}

func TestScanJobSpecValidateRequiresDomainForDPI(t *testing.T) {
	spec := validJobSpec()
	spec.DoDPI = true
	if err := spec.Validate(); err == nil {
		t.Fatal("expected missing DPI domain to fail")
	}
	spec.Domain = "youtube.com"
	if err := spec.Validate(); err != nil {
		t.Fatalf("valid DPI domain rejected: %v", err)
	}
}

func TestParseScanTargetSupportsPerTargetPorts(t *testing.T) {
	cases := map[string]string{
		"8.8.8.8":                     "8.8.8.8",
		"104.20.42.91 80":             "104.20.42.91 80",
		"1.1.1.1:443":                 "1.1.1.1 443",
		"[2606:4700:4700::1111]:8443": "2606:4700:4700::1111 8443",
		"2606:4700:4700::1111":        "2606:4700:4700::1111",
	}
	for input, want := range cases {
		got, err := ParseScanTarget(input)
		if err != nil {
			t.Errorf("ParseScanTarget(%q): %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("ParseScanTarget(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestScanJobSpecAllowsSameIPOnDifferentExplicitPorts(t *testing.T) {
	spec := validJobSpec()
	spec.Targets = []string{"8.8.8.8 80", "8.8.8.8 443"}
	if err := spec.Validate(); err != nil {
		t.Fatalf("distinct explicit ports for one IP should be accepted: %v", err)
	}
}

func TestScanJobSpecValidateResultsRequiresExactAssignedPairs(t *testing.T) {
	spec := validJobSpec()
	good := []ProbeResult{
		{IP: "8.8.8.8", Port: 443, IsAlive: true},
		{IP: "1.1.1.1", Port: 443, IsAlive: true},
	}
	if err := spec.ValidateResults(good); err != nil {
		t.Fatalf("valid result set rejected: %v", err)
	}
	if err := spec.ValidateResults(good[:1]); err == nil {
		t.Fatal("incomplete result set must be rejected")
	}
	extra := append(append([]ProbeResult(nil), good...), ProbeResult{IP: "9.9.9.9", Port: 443})
	if err := spec.ValidateResults(extra); err == nil {
		t.Fatal("extra target must be rejected")
	}
	duplicate := []ProbeResult{good[0], good[0]}
	if err := spec.ValidateResults(duplicate); err == nil {
		t.Fatal("duplicate result pair must be rejected")
	}
}

func TestScanJobSpecValidateResultsHonorsPerTargetPorts(t *testing.T) {
	spec := validJobSpec()
	spec.Targets = []string{"8.8.8.8 80", "1.1.1.1"}
	got := []ProbeResult{
		{IP: "8.8.8.8", Port: 80},
		{IP: "1.1.1.1", Port: 443},
	}
	if err := spec.ValidateResults(got); err != nil {
		t.Fatalf("per-target port results rejected: %v", err)
	}
	got[0].Port = 443
	if err := spec.ValidateResults(got); err == nil {
		t.Fatal("wrong per-target port must be rejected")
	}
}
