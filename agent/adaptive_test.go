package main

import (
	"reflect"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func adaptiveSpec() models.ScanJobSpec {
	return models.ScanJobSpec{Timeout: "3s", Workers: 20}
}

func throttleAdaptiveSpec() models.ScanJobSpec {
	spec := adaptiveSpec()
	spec.DoThrottle = true
	spec.ThrottleSamples = 6
	spec.ThrottleInterval = "50ms"
	return spec
}

func controlReport(status string, observedAt time.Time, rtts ...float64) *models.ControlCheckReport {
	configured := len(rtts)
	if status == "degraded" || configured == 0 {
		configured++
	}
	report := &models.ControlCheckReport{
		Status: status, ObservedAt: observedAt,
		ConfiguredEndpoints: configured, HealthyEndpoints: len(rtts),
	}
	for i, rtt := range rtts {
		hostname := "control-" + string(rune('a'+i)) + ".example"
		report.Observations = append(report.Observations, models.ControlObservation{
			Endpoint: hostname, Hostname: hostname,
			Address: "8.8.8.8", AddressFamily: "ipv4", Resolver: "system",
			ObservedAt: observedAt, DNSSuccess: true, TCPSuccess: true, TLSSuccess: true,
			TCPConnectMs: rtt / 2, TLSHandshakeMs: rtt / 2,
		})
	}
	for i := len(rtts); i < configured; i++ {
		hostname := "control-unavailable-" + string(rune('a'+i)) + ".example"
		report.Observations = append(report.Observations, models.ControlObservation{
			Endpoint: hostname, Hostname: hostname, AddressFamily: "unknown",
			Resolver: "system", ObservedAt: observedAt,
			DNSErrorType: "DNS_ERROR", DNSErrorCode: "TIMEOUT", DNSErrorDetail: "control unavailable",
		})
	}
	return report
}

func TestAdaptScanParametersCapsWorkersByCPUWithoutIncreasingLoad(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	effective, decision := adaptScanParameters(adaptiveSpec(), nil, 4, now)
	if effective.Workers != 8 || effective.Timeout != "3s" {
		t.Fatalf("effective spec = %+v, want workers=8 timeout=3s", effective)
	}
	if decision.ControlStatus != "unknown" || !reflect.DeepEqual(decision.Reasons, []string{"cpu_worker_cap"}) {
		t.Fatalf("unexpected adaptive decision: %+v", decision)
	}
}

func TestAdaptScanParametersReducesWorkersAndRaisesTimeoutOnDegradedHighRTT(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	report := controlReport("degraded", now.Add(-time.Minute), 1000)
	effective, decision := adaptScanParameters(adaptiveSpec(), report, 4, now)
	if effective.Workers != 4 || effective.Timeout != "4s" {
		t.Fatalf("effective spec = %+v, want workers=4 timeout=4s", effective)
	}
	want := []string{"cpu_worker_cap", "control_degraded", "control_rtt_timeout_floor"}
	if !reflect.DeepEqual(decision.Reasons, want) {
		t.Fatalf("reasons = %v, want %v", decision.Reasons, want)
	}
	if decision.ControlMedianRTTMs != 1000 {
		t.Fatalf("median control RTT = %.2fms, want 1000ms", decision.ControlMedianRTTMs)
	}
}

func TestAdaptScanParametersUnavailableControlUsesOneWorker(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	report := controlReport("unavailable", now.Add(-time.Minute))
	effective, decision := adaptScanParameters(adaptiveSpec(), report, 8, now)
	if effective.Workers != 1 || effective.Timeout != "3s" || decision.ControlStatus != "unavailable" {
		t.Fatalf("unexpected unavailable-control policy: spec=%+v decision=%+v", effective, decision)
	}
}

func TestAdaptScanParametersIgnoresStaleControlReport(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	report := controlReport("unavailable", now.Add(-31*time.Minute))
	effective, decision := adaptScanParameters(adaptiveSpec(), report, 4, now)
	if effective.Workers != 8 || effective.Timeout != "3s" || decision.ControlStatus != "stale" {
		t.Fatalf("stale control data influenced policy: spec=%+v decision=%+v", effective, decision)
	}
}

func TestAdaptScanParametersCapsTimeoutAndNeverReducesIt(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	report := controlReport("healthy", now, 5000)
	effective, _ := adaptScanParameters(adaptiveSpec(), report, 64, now)
	if effective.Timeout != "10s" || effective.Workers != 20 {
		t.Fatalf("effective spec = %+v, want timeout cap 10s and unchanged workers", effective)
	}
	report = controlReport("healthy", now, 100)
	effective, _ = adaptScanParameters(adaptiveSpec(), report, 64, now)
	if effective.Timeout != "3s" {
		t.Fatalf("fast control path must not reduce requested timeout: %s", effective.Timeout)
	}
}

func TestAdaptThrottleParametersReduceLoadForDegradedControl(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name          string
		status        string
		rtt           float64
		wantSamples   int
		wantInterval  string
		wantReason    string
	}{
		{name: "degraded", status: "degraded", rtt: 100, wantSamples: 3, wantInterval: "100ms", wantReason: "control_degraded_throttle"},
		{name: "unavailable", status: "unavailable", wantSamples: 1, wantInterval: "250ms", wantReason: "control_unavailable_throttle"},
		{name: "high RTT", status: "healthy", rtt: 1000, wantSamples: 3, wantInterval: "100ms", wantReason: "control_rtt_throttle"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var report *models.ControlCheckReport
			if test.rtt > 0 {
				report = controlReport(test.status, now.Add(-time.Minute), test.rtt)
			} else {
				report = controlReport(test.status, now.Add(-time.Minute))
			}
			effective, decision := adaptScanParameters(throttleAdaptiveSpec(), report, 8, now)
			if effective.ThrottleSamples != test.wantSamples || effective.ThrottleInterval != test.wantInterval {
				t.Fatalf("effective throttle = %d samples / %s, want %d / %s",
					effective.ThrottleSamples, effective.ThrottleInterval, test.wantSamples, test.wantInterval)
			}
			found := false
			for _, reason := range decision.Reasons {
				found = found || reason == test.wantReason
			}
			if !found {
				t.Fatalf("decision reasons %v do not include %q", decision.Reasons, test.wantReason)
			}
		})
	}
}

func TestRunConfigForReportRecordsAdaptiveDecision(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	requested := throttleAdaptiveSpec()
	report := controlReport("degraded", now, 1000)
	effective, decision := adaptScanParameters(requested, report, 4, now)
	config := runConfigForReportWithAdaptive(map[string]string{"timeout": effective.Timeout, "workers": "4"}, requested, effective, decision)
	if err := models.ValidateRunConfig(config); err != nil {
		t.Fatalf("adaptive run_config is invalid: %v", err)
	}
	for key, want := range map[string]string{
		"requested_timeout": "3s", "effective_timeout": "4s",
		"requested_workers": "20", "effective_workers": "4",
		"requested_do_throttle": "true", "effective_do_throttle": "true",
		"requested_throttle_samples": "6", "effective_throttle_samples": "3",
		"requested_throttle_interval": "50ms", "effective_throttle_interval": "100ms",
		"control_health": "degraded", "adaptive_policy_version": "1",
	} {
		if config[key] != want {
			t.Errorf("run_config[%s] = %q, want %q", key, config[key], want)
		}
	}
}
