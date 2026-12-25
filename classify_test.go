package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func dialErr(errno syscall.Errno) error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}
}

func TestClassifyErrorTypes(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"canceled", context.Canceled, errTypeCanceled},
		{"wrapped canceled", fmt.Errorf("probe: %w", context.Canceled), errTypeCanceled},
		{"deadline", context.DeadlineExceeded, "TIMEOUT"},
		{"refused", dialErr(syscall.ECONNREFUSED), "CONN_REFUSED"},
		{"reset", dialErr(syscall.ECONNRESET), "CONN_RESET"},
		{"broken pipe", dialErr(syscall.EPIPE), "CONN_RESET"},
		{"aborted", dialErr(syscall.ECONNABORTED), "CONN_ABORTED"},
		{"host unreachable", dialErr(syscall.EHOSTUNREACH), "HOST_UNREACH"},
		{"network unreachable", dialErr(syscall.ENETUNREACH), "NET_UNREACH"},
		{"permission denied", dialErr(syscall.EACCES), "LOCAL_DENIED"},
		{"operation not permitted", dialErr(syscall.EPERM), "LOCAL_DENIED"},
		{"too many open files", dialErr(syscall.EMFILE), "LOCAL_RESOURCE"},
		{"no buffer space", dialErr(syscall.ENOBUFS), "LOCAL_RESOURCE"},
		{"other errno", dialErr(syscall.EINVAL), "SYSCALL_ERROR"},
		{"dns not found", &net.DNSError{Err: "no such host", Name: "x.example", IsNotFound: true}, "DNS_NXDOMAIN"},
		{"dns timeout", &net.DNSError{Err: "i/o timeout", Name: "x.example", IsTimeout: true}, "DNS_TIMEOUT"},
		{"dns other", &net.DNSError{Err: "server misbehaving", Name: "x.example"}, "DNS_ERROR"},
		{"eof", io.EOF, "EOF"},
		{"unexpected eof", fmt.Errorf("read: %w", io.ErrUnexpectedEOF), "EOF"},
		{"tls", errors.New("tls: handshake failure"), "TLS_ERROR"},
		{"x509", errors.New("x509: certificate signed by unknown authority"), "TLS_ERROR"},
		{"unknown", errors.New("boom"), "UNKNOWN"},
	}
	for _, tt := range tests {
		got, _ := ClassifyError(tt.err)
		if got != tt.want {
			t.Errorf("%s: ClassifyError = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestClassifyErrorDetailed(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantType string
		wantCode string
	}{
		{"nil", nil, "", ""},
		{"refused", dialErr(syscall.ECONNREFUSED), "CONN_REFUSED", "ECONNREFUSED"},
		{"wrapped timeout", fmt.Errorf("probe: %w", dialErr(syscall.ETIMEDOUT)), "TIMEOUT", "ETIMEDOUT"},
		{"host unreachable", dialErr(syscall.EHOSTUNREACH), "HOST_UNREACH", "EHOSTUNREACH"},
		{"network unreachable", dialErr(syscall.ENETUNREACH), "NET_UNREACH", "ENETUNREACH"},
		{"deadline", context.DeadlineExceeded, "TIMEOUT", "DEADLINE_EXCEEDED"},
		{"canceled", context.Canceled, errTypeCanceled, "CANCELED"},
		{"dns timeout", &net.DNSError{Err: "i/o timeout", Name: "x.example", IsTimeout: true}, "DNS_TIMEOUT", "DNS_TIMEOUT"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyErrorDetailed(tt.err)
			if got.Type != tt.wantType || got.Code != tt.wantCode {
				t.Fatalf("ClassifyErrorDetailed = {Type:%q Code:%q}, want {Type:%q Code:%q}", got.Type, got.Code, tt.wantType, tt.wantCode)
			}
			if tt.err == nil {
				if got.Detail != "" {
					t.Fatalf("nil error detail = %q, want empty", got.Detail)
				}
			} else if got.Detail != tt.err.Error() {
				t.Fatalf("detail = %q, want original error %q", got.Detail, tt.err.Error())
			}
		})
	}
}

func TestProbeIPWithCancelledContextReturnsNoMeasurement(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot listen: %v", err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := probeIP("127.0.0.1", port, probeConfig{ctx: ctx, timeout: time.Second})
	if res.ErrorType != errTypeCanceled {
		t.Fatalf("ErrorType = %q, want %q", res.ErrorType, errTypeCanceled)
	}
	if res.IsAlive || res.Verdict != "" || res.ObservedAt != nil || res.MethodologyVersion != "" {
		t.Fatalf("a cancelled probe must carry no measurement data: %+v", res)
	}
}

func TestProbeIPWithoutContextStillMeasures(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot listen: %v", err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port

	res := probeIP("127.0.0.1", port, probeConfig{timeout: time.Second})
	if !res.IsAlive || res.ErrorType != "" || res.ObservedAt == nil || res.MethodologyVersion != methodologyVersion {
		t.Fatalf("normal probe broken by the context change: %+v", res)
	}
}


func TestBuildProbeObservationsPreservesStructuredTCPError(t *testing.T) {
	res := ProbeResult{
		IsAlive:     false,
		ErrorType:   "TIMEOUT",
		ErrorCode:   "ETIMEDOUT",
		ErrorStage:  "TCP_CONNECT",
		ErrorDetail: "dial tcp 192.0.2.10:443: i/o timeout",
	}
	observations := buildProbeObservations(res, "192.0.2.10", 443)
	if len(observations) != 1 || observations[0].TCP == nil {
		t.Fatalf("expected one TCP observation, got %+v", observations)
	}

	tcp := observations[0].TCP
	if tcp.ErrorType != res.ErrorType ||
		tcp.ErrorCode != res.ErrorCode ||
		tcp.ErrorStage != res.ErrorStage ||
		tcp.ErrorDetail != res.ErrorDetail {
		t.Fatalf("structured error metadata was not propagated: %+v", tcp)
	}
	if tcp.Error != res.ErrorType {
		t.Fatalf("legacy error = %q, want %q", tcp.Error, res.ErrorType)
	}

	// Keep the shared model type explicit in this test: this payload is what
	// the agent serializes and the server persists in the observations envelope.
	var _ *models.TCPObservation = tcp
}
