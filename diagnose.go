package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	utls "github.com/refraction-networking/utls"
)

// Verdicts describe what one vantage point observed. "SUSPECTED" verdicts are
// heuristics: confirm them by comparing agents in different networks.
const (
	VerdictOK               = "OK"
	VerdictUnreachable      = "UNREACHABLE" // Legacy only; new transport failures use INDETERMINATE.
	VerdictIndeterminate    = "INDETERMINATE"
	VerdictMeasurementError = "MEASUREMENT_ERROR"
	VerdictPortClosed       = "PORT_CLOSED"
	VerdictSNIBlock         = "SNI_BLOCK_SUSPECTED"
	VerdictFingerprint      = "TLS_FINGERPRINT_SUSPECTED"
	VerdictTLSBlock         = "TLS_BLOCK_SUSPECTED"
	VerdictTLSUnavailable   = "TLS_UNAVAILABLE"
	VerdictBlockPage        = "HTTP_BLOCKPAGE"
	VerdictUnstable         = "UNSTABLE"
)

const (
	outcomeOK            = "ok"
	outcomeAlert         = "alert"
	outcomeReset         = "reset"
	outcomeTimeout       = "timeout"
	outcomeEOF           = "eof"
	outcomeError         = "error"
	outcomeConnectFailed = "connect_failed"

	handshakeAttempts = 3
)

func classifyHandshake(err error) string {
	var netErr net.Error
	switch {
	case err == nil:
		return outcomeOK
	case errors.As(err, &netErr) && netErr.Timeout():
		return outcomeTimeout
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return outcomeReset
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return outcomeEOF
	case strings.Contains(err.Error(), "remote error"):
		return outcomeAlert
	}
	return outcomeError
}

// interfered means the connection was cut or went silent mid-handshake.
func interfered(o string) bool {
	return o == outcomeReset || o == outcomeTimeout || o == outcomeEOF
}

// responded means something on the path answered the ClientHello.
func responded(o string) bool {
	return o == outcomeOK || o == outcomeAlert || o == outcomeError
}

type handshakeResult struct {
	Outcome     string
	Attempts    int
	Version     string
	CipherSuite string
	ALPN        string
	DurationMs  float64

	ErrorType   string
	ErrorCode   string
	ErrorStage  string
	ErrorDetail string
}

func handshakeOnce(ip string, port int, sni string, chrome bool, timeout time.Duration) handshakeResult {
	started := time.Now()
	conn, err := dialTLSConn(ip, port, timeout)
	if err != nil {
		classification := ClassifyErrorDetailed(err)
		return handshakeResult{
			Outcome: outcomeConnectFailed, Attempts: 1, DurationMs: float64(time.Since(started).Microseconds()) / 1000,
			ErrorType: classification.Type, ErrorCode: classification.Code,
			ErrorStage: "TLS_CONNECT", ErrorDetail: classification.Detail,
		}
	}
	defer conn.Close()

	var version uint16
	var cipherSuite uint16
	var negotiatedProtocol string
	if chrome {
		client := utls.UClient(conn, &utls.Config{ServerName: sni, InsecureSkipVerify: true}, utls.HelloChrome_120)
		err = client.Handshake()
		state := client.ConnectionState()
		version, cipherSuite, negotiatedProtocol = state.Version, state.CipherSuite, state.NegotiatedProtocol
	} else {
		client := tls.Client(conn, &tls.Config{ServerName: sni, InsecureSkipVerify: true})
		err = client.Handshake()
		state := client.ConnectionState()
		version, cipherSuite, negotiatedProtocol = state.Version, state.CipherSuite, state.NegotiatedProtocol
	}
	result := handshakeResult{
		Outcome: classifyHandshake(err), Attempts: 1,
		DurationMs: float64(time.Since(started).Microseconds()) / 1000,
	}
	if err != nil {
		classification := ClassifyErrorDetailed(err)
		result.ErrorType, result.ErrorCode = classification.Type, classification.Code
		result.ErrorStage, result.ErrorDetail = "TLS_HANDSHAKE", classification.Detail
		return result
	}
	result.Version = tls.VersionName(version)
	result.CipherSuite = tls.CipherSuiteName(cipherSuite)
	result.ALPN = negotiatedProtocol
	return result
}

// handshake retries failures and returns the most frequent outcome. The
// selected failure retains its structured diagnostic; success stops retries.
func handshake(ip string, port int, sni string, chrome bool, timeout time.Duration) handshakeResult {
	counts := map[string]int{}
	best := handshakeResult{}
	for i := 0; i < handshakeAttempts; i++ {
		current := handshakeOnce(ip, port, sni, chrome, timeout)
		if current.Outcome == outcomeOK {
			current.Attempts = i + 1
			return current
		}
		counts[current.Outcome]++
		if best.Outcome == "" || counts[current.Outcome] > counts[best.Outcome] {
			best = current
		}
		best.Attempts = i + 1
	}
	return best
}

func dpiVerdict(chrome, std, noSNI, control string) string {
	switch {
	case interfered(chrome) && interfered(std) && (responded(noSNI) || responded(control)):
		return VerdictSNIBlock
	case interfered(chrome) && responded(std), interfered(std) && responded(chrome):
		return VerdictFingerprint
	case interfered(chrome) && interfered(std) && interfered(noSNI) && interfered(control):
		return VerdictTLSBlock
	case chrome != outcomeOK && std != outcomeOK && noSNI != outcomeOK:
		return VerdictTLSUnavailable
	}
	return ""
}

var blockPageMarkers = []string{
	"eais.rkn.gov.ru", "blocklist.rkn.gov.ru", "warning.rt.ru", "blocked.mts.ru",
	"blackhole.beeline.ru", "block.megafon", "доступ ограничен", "доступ к ресурсу заблокирован",
	"доступ к запрашиваемому ресурсу", "ресурс заблокирован",
}

func isBlockPage(status int, location, body string) bool {
	if status == http.StatusUnavailableForLegalReasons {
		return true
	}
	text := strings.ToLower(location + "\n" + body)
	for _, marker := range blockPageMarkers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// probeHTTP sends a plain HTTP request for host to address without following
// redirects and reports whether the answer is a known block page.
func probeHTTP(address, host string, timeout time.Duration) (status int, blocked bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/", nil)
	if err != nil {
		return 0, false
	}
	req.Host = host
	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, isBlockPage(resp.StatusCode, resp.Header.Get("Location"), string(body))
}

func httpAddress(ip string) string { return net.JoinHostPort(ip, strconv.Itoa(80)) }

func tcpAttemptsDisagree(r ProbeResult) bool {
	seen := false
	var firstSuccess bool
	var firstErrorType, firstErrorCode string
	for _, observation := range r.Observations {
		if observation.TCP == nil {
			continue
		}
		if !seen {
			seen = true
			firstSuccess = observation.TCP.Success
			firstErrorType = observation.TCP.ErrorType
			firstErrorCode = observation.TCP.ErrorCode
			continue
		}
		if firstSuccess != observation.TCP.Success ||
			firstErrorType != observation.TCP.ErrorType ||
			firstErrorCode != observation.TCP.ErrorCode {
			return true
		}
	}
	return false
}

func overallVerdict(r ProbeResult) string {
	switch {
	case tcpAttemptsDisagree(r):
		return VerdictUnstable
	case !r.IsAlive && r.ErrorType == "CONN_REFUSED":
		return VerdictPortClosed
	case !r.IsAlive && strings.HasPrefix(r.ErrorType, "LOCAL_"):
		return VerdictMeasurementError
	case !r.IsAlive:
		return VerdictIndeterminate
	case r.HTTPBlockPage:
		return VerdictBlockPage
	case r.DPI.Verdict != "":
		return r.DPI.Verdict
	case r.Throttle.IsThrottled:
		return VerdictUnstable
	}
	return VerdictOK
}

// ============== СКОРОСТЬ ПЕРЕДАЧИ ==============

const (
	speedMinBytes      = 64 << 10
	speedThrottleRatio = 0.25
	// Small files on fast links vary severalfold between runs, so a target
	// this fast is never reported as throttled.
	speedFastKbps = 10000
	speedSamples  = 3
)

type SpeedTest struct {
	URL         string  `json:"url"`
	ControlURL  string  `json:"control_url"`
	TargetKbps  float64 `json:"target_kbps"`
	ControlKbps float64 `json:"control_kbps"`
	Throttled   bool    `json:"throttled"`
	Error       string  `json:"error,omitempty"`
}

// publicOnlyClient refuses to connect to private or local addresses, because
// speed test URLs may come from a remote job.
func publicOnlyClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return fmt.Errorf("speed test address is not public")
		}
		return nil
	}}
	return &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true}}
}

// downloadSpeed reads at most limit bytes. A transfer cut short by the
// deadline still yields the speed reached so far.
func downloadSpeed(client *http.Client, rawURL string, limit int64, timeout time.Duration) (kbps float64, n int64, err error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return 0, 0, fmt.Errorf("speed URL must be http or https")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	start := time.Now()
	n, err = io.Copy(io.Discard, io.LimitReader(resp.Body, limit))
	seconds := time.Since(start).Seconds()
	if seconds <= 0 {
		seconds = 0.001
	}
	return float64(n) * 8 / 1000 / seconds, n, err
}

func isThrottled(targetKbps, controlKbps float64) bool {
	return targetKbps < speedFastKbps && targetKbps < controlKbps*speedThrottleRatio
}

// bestSpeed keeps the fastest of several downloads to smooth out noise.
func bestSpeed(client *http.Client, rawURL string, limit int64, timeout time.Duration) (kbps float64, n int64, err error) {
	for i := 0; i < speedSamples; i++ {
		sampleKbps, sampleBytes, sampleErr := downloadSpeed(client, rawURL, limit, timeout)
		if i == 0 || (sampleBytes >= speedMinBytes && sampleKbps > kbps) || sampleBytes > n && n < speedMinBytes {
			kbps, n, err = sampleKbps, sampleBytes, sampleErr
		}
		// A stalled or refused download would only repeat the full timeout.
		if sampleErr != nil {
			break
		}
	}
	return kbps, n, err
}

// runSpeedTest compares the target download with a control download from the
// same network.
func runSpeedTest(client *http.Client, target, control string, limit int64, timeout time.Duration) *SpeedTest {
	result := &SpeedTest{URL: target, ControlURL: control}
	controlKbps, controlBytes, controlErr := bestSpeed(client, control, limit, timeout)
	result.ControlKbps = controlKbps
	if controlBytes < speedMinBytes {
		result.Error = fmt.Sprintf("control download unusable (%d bytes, %v)", controlBytes, controlErr)
		return result
	}
	targetKbps, targetBytes, targetErr := bestSpeed(client, target, limit, timeout)
	result.TargetKbps = targetKbps
	if targetErr != nil {
		result.Error = targetErr.Error()
	}
	// Nothing received: a refusal or an HTTP error, not a slow transfer.
	// A short but complete response cannot be compared either.
	if targetBytes == 0 || (targetBytes < speedMinBytes && targetErr == nil) {
		if result.Error == "" {
			result.Error = fmt.Sprintf("target file is smaller than %d bytes", speedMinBytes)
		}
		return result
	}
	result.Throttled = isThrottled(targetKbps, controlKbps)
	return result
}

// checkUTLS and checkStdTLS report a single handshake with a Chrome or a Go
// ClientHello. The timeout covers both connect and handshake.
func checkUTLS(ip string, port int, sni string, timeout time.Duration) bool {
	return handshakeOnce(ip, port, sni, true, timeout).Outcome == outcomeOK
}

func checkStdTLS(ip string, port int, sni string, timeout time.Duration) bool {
	return handshakeOnce(ip, port, sni, false, timeout).Outcome == outcomeOK
}
