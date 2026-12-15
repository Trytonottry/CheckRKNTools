package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDPIVerdict(t *testing.T) {
	tests := []struct{ chrome, std, noSNI, control, want string }{
		{"ok", "ok", "ok", "ok", ""},
		{"reset", "reset", "ok", "ok", VerdictSNIBlock},
		{"timeout", "timeout", "alert", "timeout", VerdictSNIBlock},
		{"reset", "ok", "ok", "ok", VerdictFingerprint},
		{"ok", "eof", "ok", "ok", VerdictFingerprint},
		{"reset", "reset", "reset", "reset", VerdictTLSBlock},
		{"alert", "alert", "alert", "alert", VerdictTLSUnavailable},
		{"alert", "alert", "ok", "ok", ""},
	}
	for _, tt := range tests {
		if got := dpiVerdict(tt.chrome, tt.std, tt.noSNI, tt.control); got != tt.want {
			t.Errorf("dpiVerdict(%s,%s,%s,%s) = %q, want %q", tt.chrome, tt.std, tt.noSNI, tt.control, got, tt.want)
		}
	}
}

func TestClassifyHandshakeEOF(t *testing.T) {
	if got := classifyHandshake(io.ErrUnexpectedEOF); got != outcomeEOF {
		t.Fatal(got)
	}
}

func TestProbeHTTPDetectsBlockPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "blocked.example" {
			http.Redirect(w, r, "http://warning.rt.ru/?x", http.StatusFound)
		}
	}))
	defer server.Close()
	address := strings.TrimPrefix(server.URL, "http://")
	if status, blocked := probeHTTP(address, "blocked.example", time.Second); status != http.StatusFound || !blocked {
		t.Fatalf("status=%d blocked=%v", status, blocked)
	}
	if _, blocked := probeHTTP(address, "fine.example", time.Second); blocked {
		t.Fatal("clean page reported as blocked")
	}
}

func TestIsThrottled(t *testing.T) {
	if isThrottled(170000, 1100000) {
		t.Fatal("noise on a fast link reported as throttling")
	}
	if !isThrottled(500, 50000) || isThrottled(4000, 8000) {
		t.Fatal("unexpected result for slow links")
	}
}

func TestRunSpeedTestDetectsSlowTarget(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 256<<10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slow" {
			_, _ = w.Write(payload)
			return
		}
		for i := 0; i < len(payload); i += 16 << 10 {
			_, _ = w.Write(payload[i : i+16<<10])
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	}))
	defer server.Close()
	client := server.Client()
	got := runSpeedTest(client, server.URL+"/slow", server.URL+"/fast", 1<<20, 10*time.Second)
	if !got.Throttled {
		t.Fatalf("slow target not detected: %+v", got)
	}
	if missing := runSpeedTest(client, "http://127.0.0.1:1/", server.URL+"/fast", 1<<20, time.Second); missing.Throttled || missing.Error == "" {
		t.Fatalf("unreachable target must be an error, not throttling: %+v", missing)
	}
	if _, _, err := downloadSpeed(publicOnlyClient(), server.URL+"/fast", 1<<20, time.Second); err == nil {
		t.Fatal("loopback address must be rejected")
	}
}
