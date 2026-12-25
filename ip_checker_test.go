package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func TestClassifyDPIResultsReportsDifferencesNotBlocks(t *testing.T) {
	tests := []struct {
		name             string
		utls, std, noSNI bool
		wantClientDiff   bool
		wantSNIDiff      bool
	}{
		{
			name: "all handshakes succeed",
			utls: true, std: true, noSNI: true,
		},
		{
			name: "TLS client behavior differs",
			utls: false, std: true, noSNI: true,
			wantClientDiff: true,
		},
		{
			name: "TLS client behavior differs in reverse direction",
			utls: true, std: false, noSNI: false,
			wantClientDiff: true,
		},
		{
			name: "SNI behavior differs",
			utls: true, std: true, noSNI: false,
			wantSNIDiff: true,
		},
		{
			name: "SNI behavior differs in reverse direction",
			utls: false, std: false, noSNI: true,
			wantSNIDiff: true,
		},
		{
			name: "all handshakes fail",
			utls: false, std: false, noSNI: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyDPIResults(tt.utls, tt.std, tt.noSNI)
			if got.TLSClientBehaviorDiff != tt.wantClientDiff {
				t.Fatalf("TLSClientBehaviorDiff = %v, want %v", got.TLSClientBehaviorDiff, tt.wantClientDiff)
			}
			if got.SNIBehaviorDiff != tt.wantSNIDiff {
				t.Fatalf("SNIBehaviorDiff = %v, want %v", got.SNIBehaviorDiff, tt.wantSNIDiff)
			}
			if want := !tt.utls && !tt.std && !tt.noSNI; got.AllHandshakesFailed != want {
				t.Fatalf("AllHandshakesFailed = %v, want %v", got.AllHandshakesFailed, want)
			}
			if got.BlockedByIP || got.BlockedBySNI || got.Fingerprinted {
				t.Fatalf("handshake results must not be promoted to confirmed block/fingerprint: %+v", got)
			}
		})
	}
}

func TestParseProbeTarget(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantIP   string
		wantPort int
		wantErr  bool
	}{
		{name: "IPv4 uses global ports", input: "8.8.8.8", wantIP: "8.8.8.8"},
		{name: "space separated port", input: "104.20.42.91 80", wantIP: "104.20.42.91", wantPort: 80},
		{name: "IPv4 colon separated port", input: "1.1.1.1:443", wantIP: "1.1.1.1", wantPort: 443},
		{name: "IPv6 with port", input: "[2001:db8::1]:8443", wantIP: "2001:db8::1", wantPort: 8443},
		{name: "bare IPv6", input: "2001:db8::1", wantIP: "2001:db8::1"},
		{name: "inline comment", input: "8.8.8.8 # resolver", wantIP: "8.8.8.8"},
		{name: "empty comment", input: "  # target list"},
		{name: "invalid IP", input: "not-an-ip", wantErr: true},
		{name: "invalid port", input: "8.8.8.8 70000", wantErr: true},
		{name: "extra fields", input: "8.8.8.8 443 extra", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseProbeTarget(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseProbeTarget() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if got.IP != tt.wantIP || got.Port != tt.wantPort {
				t.Fatalf("parseProbeTarget() = %+v, want IP=%q Port=%d", got, tt.wantIP, tt.wantPort)
			}
		})
	}
}

func TestParsePortList(t *testing.T) {
	ports, err := parsePortList("443, 80,443")
	if err != nil {
		t.Fatalf("parsePortList() error = %v", err)
	}
	if len(ports) != 2 || ports[0] != 443 || ports[1] != 80 {
		t.Fatalf("unexpected ports: %#v", ports)
	}

	for _, invalid := range []string{"", "443,70000", "0", "abc", "443,"} {
		if _, err := parsePortList(invalid); err == nil {
			t.Errorf("parsePortList(%q) expected an error", invalid)
		}
	}
}

func TestLoadProbeTargets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ips.txt")
	content := "# comment\n8.8.8.8\n104.20.42.91 80\n[2001:db8::1]:443 # explicit port\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	targets, err := loadProbeTargets(path, "")
	if err != nil {
		t.Fatalf("loadProbeTargets() error = %v", err)
	}
	if len(targets) != 3 {
		t.Fatalf("got %d targets, want 3", len(targets))
	}
	if targets[0].IP != "8.8.8.8" || targets[0].Port != 0 {
		t.Fatalf("unexpected default-port target: %+v", targets[0])
	}
	if targets[1].IP != "104.20.42.91" || targets[1].Port != 80 {
		t.Fatalf("explicit port was not parsed: %+v", targets[1])
	}
	if targets[2].IP != "2001:db8::1" || targets[2].Port != 443 {
		t.Fatalf("bracketed IPv6 target was not parsed: %+v", targets[2])
	}
}

func TestLoadProbeTargetsReportsInvalidLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ips.txt")
	if err := os.WriteFile(path, []byte("8.8.8.8\nnot-an-ip\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := loadProbeTargets(path, "")
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("expected line-numbered validation error, got %v", err)
	}
}

func TestLoadProbeTargetsRejectsOverlongLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ips.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 1024*1024+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadProbeTargets(path, ""); err == nil {
		t.Fatal("expected scanner error for line larger than 1 MiB")
	}
}

func TestExpandProbeJobsHonorsPerTargetPort(t *testing.T) {
	targets := []ProbeTarget{
		{IP: "8.8.8.8"},
		{IP: "1.1.1.1", Port: 8443},
	}
	jobs, err := expandProbeJobs(targets, []int{443, 80})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3", len(jobs))
	}
	if jobs[0] != (probeJob{ip: "8.8.8.8", port: 443}) ||
		jobs[1] != (probeJob{ip: "8.8.8.8", port: 80}) ||
		jobs[2] != (probeJob{ip: "1.1.1.1", port: 8443}) {
		t.Fatalf("unexpected jobs: %+v", jobs)
	}
}

func TestExpandProbeJobsRequiresDefaultPort(t *testing.T) {
	_, err := expandProbeJobs([]ProbeTarget{{IP: "8.8.8.8"}}, nil)
	if err == nil {
		t.Fatal("expected an error when no target or global port is specified")
	}
}

func TestTLSHandshakesHonorTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	// Accept connections but never send a TLS ServerHello. The client must
	// stop waiting because dialTLSConn sets a deadline on the whole socket.
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(io.Discard, conn)
			}(conn)
		}
	}()

	port := listener.Addr().(*net.TCPAddr).Port
	checks := []struct {
		name string
		fn   func(string, int, string, time.Duration) bool
	}{
		{name: "stdlib", fn: checkStdTLS},
		{name: "uTLS", fn: checkUTLS},
	}

	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			started := time.Now()
			result := make(chan bool, 1)
			go func() {
				result <- check.fn("127.0.0.1", port, "example.test", 150*time.Millisecond)
			}()

			select {
			case success := <-result:
				if success {
					t.Fatal("handshake unexpectedly succeeded")
				}
				if elapsed := time.Since(started); elapsed > 750*time.Millisecond {
					t.Fatalf("handshake exceeded deadline tolerance: %s", elapsed)
				}
			case <-time.After(750 * time.Millisecond):
				t.Fatal("TLS handshake did not respect configured timeout")
			}
		})
	}
}

func TestPrintStatsWithEmptyResultsDoesNotDivideByZero(t *testing.T) {
	// The function is intentionally exercised with empty input to cover the
	// percentage calculations. Output is incidental, so no assertion needed.
	printStats(nil)
}

func TestDialTLSConnRejectsNonPositiveTimeout(t *testing.T) {
	for _, timeout := range []time.Duration{0, -time.Second} {
		if conn, err := dialTLSConn("127.0.0.1", 443, timeout); err == nil {
			if conn != nil {
				_ = conn.Close()
			}
			t.Errorf("dialTLSConn timeout=%s expected error", timeout)
		}
	}
}

func TestBuildProbeObservationsPreservesTCPAndFailedTLS(t *testing.T) {
	result := ProbeResult{
		IP: "192.0.2.10", Port: 443, IsAlive: true, TCPHandshakeMs: 12.5,
		DPI: DPIAnalysis{TLSObservations: []models.TLObservation{
			{
				Profile: "stdlib_sni", Success: false, Outcome: outcomeTimeout,
				Attempts: 3, ServerName: "example.test", ErrorType: "TIMEOUT",
				ErrorCode: "DEADLINE_EXCEEDED", ErrorStage: "TLS_HANDSHAKE",
				ErrorDetail: "read tcp: i/o timeout",
			},
		}},
	}
	observations := buildProbeObservations(result, result.IP, result.Port)
	if len(observations) != 2 {
		t.Fatalf("got %d observations, want TCP + TLS", len(observations))
	}
	if observations[0].TCP == nil || !observations[0].TCP.Success {
		t.Fatal("successful TCP observation was not preserved")
	}
	tlsObservation := observations[1]
	if tlsObservation.TLS == nil {
		t.Fatal("TLS observation missing")
	}
	if err := tlsObservation.Validate(); err != nil {
		t.Fatalf("failed TLS observation should validate without negotiated parameters: %v", err)
	}
	if tlsObservation.TLS.Version != "" || tlsObservation.TLS.CipherSuite != "" {
		t.Fatalf("failed handshake must not invent negotiated parameters: %+v", tlsObservation.TLS)
	}
	if tlsObservation.TLS.ErrorStage != "TLS_HANDSHAKE" || tlsObservation.TLS.ErrorCode != "DEADLINE_EXCEEDED" {
		t.Fatalf("structured TLS error metadata lost: %+v", tlsObservation.TLS)
	}
}

func TestToTLSObservationSuccessfulHandshake(t *testing.T) {
	got := toTLSObservation("stdlib_sni", "example.test", handshakeResult{
		Outcome: outcomeOK, Attempts: 1, Version: "TLS 1.3",
		CipherSuite: "TLS_AES_128_GCM_SHA256", ALPN: "h2", DurationMs: 8.5,
	})
	if err := got.Validate(); err != nil {
		t.Fatalf("successful TLS observation should validate: %v", err)
	}
	if !got.Success || got.Version != "TLS 1.3" || got.CipherSuite != "TLS_AES_128_GCM_SHA256" || got.Protocol != "h2" {
		t.Fatalf("negotiated TLS metadata missing: %+v", got)
	}
}

type testTimeoutError struct{}

func (testTimeoutError) Error() string   { return "i/o timeout" }
func (testTimeoutError) Timeout() bool   { return true }
func (testTimeoutError) Temporary() bool { return true }

func TestProbeTCPWithRetriesPersistsAttemptsAndStopsOnSuccess(t *testing.T) {
	calls := 0
	dial := func(context.Context, string, int, time.Duration) (net.Conn, error) {
		calls++
		if calls == 1 {
			return nil, testTimeoutError{}
		}
		client, server := net.Pipe()
		go server.Close()
		return client, nil
	}
	cfg := probeConfig{timeout: time.Second, repeatMaxAttempts: 2, repeatInterval: time.Millisecond}
	alive, _, classification, observations, canceled := probeTCPWithRetries(
		context.Background(), "192.0.2.1", 443, cfg, dial,
	)
	if canceled || !alive || classification.Type != "" {
		t.Fatalf("unexpected retry result: alive=%v classification=%+v canceled=%v", alive, classification, canceled)
	}
	if calls != 2 || len(observations) != 2 {
		t.Fatalf("calls=%d observations=%d, want two attempts", calls, len(observations))
	}
	first, second := observations[0].TCP, observations[1].TCP
	if first == nil || first.Attempt != 1 || first.Success || first.ErrorType != "TIMEOUT" {
		t.Fatalf("first attempt was not preserved as a timeout: %+v", first)
	}
	if second == nil || second.Attempt != 2 || !second.Success {
		t.Fatalf("successful retry was not preserved: %+v", second)
	}
}

func TestProbeTCPWithRetriesDoesNotRetryTerminalOrLocalErrors(t *testing.T) {
	for _, errType := range []string{"CONN_REFUSED", "LOCAL_DENIED", "LOCAL_RESOURCE", "UNKNOWN"} {
		if shouldRepeatTCPError(errType) {
			t.Errorf("%s must not be retried", errType)
		}
	}
	for _, errType := range []string{"TIMEOUT", "HOST_UNREACH", "NET_UNREACH", "CONN_RESET", "CONN_ABORTED"} {
		if !shouldRepeatTCPError(errType) {
			t.Errorf("%s must be retried", errType)
		}
	}
	calls := 0
	dial := func(context.Context, string, int, time.Duration) (net.Conn, error) {
		calls++
		return nil, dialErr(syscall.ECONNREFUSED)
	}
	_, _, _, observations, canceled := probeTCPWithRetries(
		context.Background(), "192.0.2.1", 443,
		probeConfig{timeout: time.Second, repeatMaxAttempts: 3, repeatInterval: time.Millisecond},
		dial,
	)
	if canceled || calls != 1 || len(observations) != 1 {
		t.Fatalf("terminal refusal was retried: calls=%d observations=%d canceled=%v", calls, len(observations), canceled)
	}
}

func TestWaitForRepeatHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitForRepeat(ctx, time.Second, nil) {
		t.Fatal("repeat wait must stop when the run context is cancelled")
	}
}

func TestOverallVerdictSeparatesIndeterminateAndUnstableTCP(t *testing.T) {
	indeterminate := ProbeResult{IsAlive: false, ErrorType: "TIMEOUT"}
	if got := overallVerdict(indeterminate); got != VerdictIndeterminate {
		t.Fatalf("timeout verdict = %q, want %q", got, VerdictIndeterminate)
	}
	local := ProbeResult{IsAlive: false, ErrorType: "LOCAL_RESOURCE"}
	if got := overallVerdict(local); got != VerdictMeasurementError {
		t.Fatalf("local error verdict = %q, want %q", got, VerdictMeasurementError)
	}
	unstable := ProbeResult{
		IsAlive: true,
		Observations: []models.Observation{
			{Protocol: "tcp", Direction: "outbound", TCP: &models.TCPObservation{Destination: "192.0.2.1:443", Attempt: 1, Success: false, ErrorType: "TIMEOUT"}},
			{Protocol: "tcp", Direction: "outbound", TCP: &models.TCPObservation{Destination: "192.0.2.1:443", Attempt: 2, Success: true}},
		},
	}
	if got := overallVerdict(unstable); got != VerdictUnstable {
		t.Fatalf("mixed TCP attempts verdict = %q, want %q", got, VerdictUnstable)
	}
}

func TestMethodologyVersionIsExplicitV2(t *testing.T) {
	if methodologyVersion != "methodology-v2" {
		t.Fatalf("methodologyVersion = %q, want methodology-v2", methodologyVersion)
	}
}
