package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/likexian/whois"
	"github.com/likexian/whois-parser"

	"ip_checker/pkg/models"
)

var (
	whoisNetNamePattern = regexp.MustCompile(`(?i)NetName:\s*(.+)`)
	whoisOrgNamePattern = regexp.MustCompile(`(?i)OrgName:\s*(.+)`)
	ansiEscapePattern   = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	geoHTTPClient       = &http.Client{Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        128,
		MaxIdleConnsPerHost: 32,
		MaxConnsPerHost:     32,
		IdleConnTimeout:     90 * time.Second,
	}}
)

// ============== МОДЕЛИ ДАННЫХ ==============

type ThrottleAnalysis struct {
	IsThrottled   bool    `json:"is_throttled"`
	AvgLatencyMs  float64 `json:"avg_latency_ms"`
	MaxLatencyMs  float64 `json:"max_latency_ms"`
	JitterMs      float64 `json:"jitter_ms"`
	PacketLossPct float64 `json:"packet_loss_pct"`
	RequestCount  int     `json:"request_count"`
}

type DPIAnalysis struct {
	// Deprecated compatibility fields. A TLS handshake comparison alone
	// cannot prove an IP block, SNI block, or JA3/JA4 fingerprint filtering.
	BlockedByIP   bool `json:"blocked_by_ip"`
	BlockedBySNI  bool `json:"blocked_by_sni"`
	Fingerprinted bool `json:"fingerprinted"`

	UTLSSuccess           bool   `json:"utls_success"`
	StdTLSSuccess         bool   `json:"std_tls_success"`
	StdTLSNoSNISuccess    bool   `json:"std_tls_no_sni_success"`
	TLSClientBehaviorDiff bool   `json:"tls_client_behavior_diff"`
	SNIBehaviorDiff       bool   `json:"sni_behavior_diff"`
	AllHandshakesFailed   bool   `json:"all_handshakes_failed"`
	ControlSNIOutcome     string `json:"control_sni_outcome,omitempty"`
	ChromeOutcome         string `json:"chrome_outcome,omitempty"`
	StdOutcome            string `json:"std_outcome,omitempty"`
	NoSNIOutcome          string `json:"no_sni_outcome,omitempty"`
	Verdict               string `json:"verdict,omitempty"`

	TLSObservations []models.TLObservation `json:"-"`
}

type ProbeResult struct {
	IP             string  `json:"ip"`
	Port           int     `json:"port"`
	IsAlive        bool    `json:"is_alive"`
	ErrorType      string  `json:"error_type,omitempty"`
	ErrorCode      string  `json:"error_code,omitempty"`
	ErrorStage     string  `json:"error_stage,omitempty"`
	ErrorDetail    string  `json:"error_detail,omitempty"`
	TCPHandshakeMs float64 `json:"tcp_handshake_ms"`
	TotalMs        float64 `json:"total_ms"`

	Throttle ThrottleAnalysis `json:"throttle_analysis,omitempty"`
	DPI      DPIAnalysis      `json:"dpi_analysis,omitempty"`

	ReverseDNS         string               `json:"reverse_dns,omitempty"`
	Country            string               `json:"country,omitempty"`
	ASN                uint                 `json:"asn,omitempty"`
	ASNOrg             string               `json:"asn_org,omitempty"`
	WhoisNetName       string               `json:"whois_net_name,omitempty"`
	WhoisOrg           string               `json:"whois_org,omitempty"`
	IsRKNInfra         bool                 `json:"is_rkn_infra,omitempty"`
	ObservedAt         *time.Time           `json:"observed_at,omitempty"`
	MethodologyVersion string               `json:"methodology_version,omitempty"`
	HTTPStatus         int                  `json:"http_status,omitempty"`
	HTTPBlockPage      bool                 `json:"http_block_page,omitempty"`
	Verdict            string               `json:"verdict,omitempty"`
	Observations       []models.Observation `json:"observations,omitempty"`
}

// ============== ДИАГНОСТИКА ОШИБОК ==============

// exitInterrupted is the exit status of a run stopped by SIGINT or SIGTERM
// before every probe finished.
const exitInterrupted = 130

// errTypeCanceled marks a probe that was interrupted before it finished. Such
// a result is not a measurement: it is never journaled or reported.
const errTypeCanceled = "CANCELED"

// ClassifyError maps a network error to a stable type. LOCAL_* types mean the
// failure happened on the measuring host, not on the path, and must not be read
// as interference.
func ClassifyError(err error) (errType, detail string) {
	if err == nil {
		return "", ""
	}
	if errors.Is(err, context.Canceled) {
		return errTypeCanceled, "Проверка прервана"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		switch {
		case dnsErr.IsNotFound:
			return "DNS_NXDOMAIN", dnsErr.Error()
		case dnsErr.IsTimeout:
			return "DNS_TIMEOUT", dnsErr.Error()
		}
		return "DNS_ERROR", dnsErr.Error()
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "TIMEOUT", netErr.Error()
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		var sysErr *os.SyscallError
		if errors.As(opErr.Err, &sysErr) {
			switch sysErr.Err {
			case syscall.ECONNREFUSED:
				return "CONN_REFUSED", "Порт закрыт"
			case syscall.ETIMEDOUT:
				return "TIMEOUT", "Таймаут (DROP)"
			case syscall.EHOSTUNREACH:
				return "HOST_UNREACH", "Хост недоступен"
			case syscall.ENETUNREACH:
				return "NET_UNREACH", "Сеть недоступна"
			case syscall.ECONNRESET, syscall.EPIPE:
				return "CONN_RESET", "Соединение сброшено (RST, возможен ТСПУ)"
			case syscall.ECONNABORTED:
				return "CONN_ABORTED", "Соединение прервано"
			case syscall.EACCES, syscall.EPERM:
				return "LOCAL_DENIED", "Запрещено локальной системой (права или firewall), не сеть"
			case syscall.EMFILE, syscall.ENFILE, syscall.ENOBUFS, syscall.ENOMEM:
				return "LOCAL_RESOURCE", "Не хватает ресурсов на узле измерения, не сеть: " + sysErr.Error()
			}
			return "SYSCALL_ERROR", sysErr.Error()
		}
		return "NET_ERROR", opErr.Error()
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "EOF", err.Error()
	}
	if strings.Contains(err.Error(), "tls:") || strings.Contains(err.Error(), "x509:") {
		return "TLS_ERROR", err.Error()
	}
	return "UNKNOWN", err.Error()
}

// ============== ПРОДВИНУТЫЙ АНАЛИЗ ==============

// dialTLSConn устанавливает TCP-соединение и ограничивает общим deadline
// время TCP connect + TLS handshake. net.Dialer.Timeout сам по себе не
// ограничивает последующий TLS handshake.
func dialTLSConn(ip string, port int, timeout time.Duration) (net.Conn, error) {
	if timeout <= 0 {
		return nil, fmt.Errorf("TLS probe timeout must be greater than zero")
	}

	started := time.Now()
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.Dial("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}

	deadline := started.Add(timeout)
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// classifyDPIResults records observable differences only. A single set of
// TLS handshakes cannot establish the cause of a failure, so legacy
// BlockedByIP/BlockedBySNI/Fingerprinted fields deliberately remain false.
func classifyDPIResults(utlsWithSNI, stdWithSNI, stdWithoutSNI bool) DPIAnalysis {
	return DPIAnalysis{
		UTLSSuccess:           utlsWithSNI,
		StdTLSSuccess:         stdWithSNI,
		StdTLSNoSNISuccess:    stdWithoutSNI,
		TLSClientBehaviorDiff: utlsWithSNI != stdWithSNI,
		SNIBehaviorDiff:       stdWithSNI != stdWithoutSNI,
		AllHandshakesFailed:   !utlsWithSNI && !stdWithSNI && !stdWithoutSNI,
	}
}

func toTLSObservation(profile, serverName string, result handshakeResult) models.TLObservation {
	return models.TLObservation{
		Profile: profile, Success: result.Outcome == outcomeOK, Outcome: result.Outcome,
		Attempts: result.Attempts, Version: result.Version, CipherSuite: result.CipherSuite,
		Protocol: result.ALPN, ServerName: serverName, HandshakeMs: result.DurationMs,
		ErrorType: result.ErrorType, ErrorCode: result.ErrorCode,
		ErrorStage: result.ErrorStage, ErrorDetail: result.ErrorDetail,
	}
}

// analyzeDPI compares TLS client behavior and SNI/no-SNI behavior.
// Differences are observations, not proof of filtering or blocking.
func analyzeDPI(ip string, port int, targetDomain, controlDomain string, timeout time.Duration) DPIAnalysis {
	if port != 443 || targetDomain == "" {
		return DPIAnalysis{}
	}

	chrome := handshake(ip, port, targetDomain, true, timeout)
	std := handshake(ip, port, targetDomain, false, timeout)
	noSNI := handshake(ip, port, "", false, timeout)
	control := handshake(ip, port, controlDomain, false, timeout)

	result := classifyDPIResults(chrome.Outcome == outcomeOK, std.Outcome == outcomeOK, noSNI.Outcome == outcomeOK)
	result.ChromeOutcome, result.StdOutcome = chrome.Outcome, std.Outcome
	result.NoSNIOutcome, result.ControlSNIOutcome = noSNI.Outcome, control.Outcome
	result.Verdict = dpiVerdict(chrome.Outcome, std.Outcome, noSNI.Outcome, control.Outcome)
	result.TLSObservations = []models.TLObservation{
		toTLSObservation("utls_chrome_sni", targetDomain, chrome),
		toTLSObservation("stdlib_sni", targetDomain, std),
		toTLSObservation("stdlib_no_sni", "", noSNI),
		toTLSObservation("stdlib_control_sni", controlDomain, control),
	}
	return result
}

// detectThrottling выполняет серию запросов для выявления искусственного замедления
func detectThrottling(ip string, port int, count int, timeout, interval time.Duration) ThrottleAnalysis {
	res := ThrottleAnalysis{RequestCount: count}
	if count <= 0 {
		return res
	}

	var latencies []float64
	successes := 0
	address := net.JoinHostPort(ip, fmt.Sprintf("%d", port))
	dialer := &net.Dialer{Timeout: timeout}

	for i := 0; i < count; i++ {
		start := time.Now()
		conn, err := dialer.Dial("tcp", address)
		latency := float64(time.Since(start).Microseconds()) / 1000.0
		if err == nil {
			_ = conn.Close()
			successes++
			latencies = append(latencies, latency)
		}
		// Не ждём после последнего замера: это не влияет на измеренные значения.
		if i+1 < count && interval > 0 {
			time.Sleep(interval)
		}
	}

	res.PacketLossPct = float64(count-successes) / float64(count) * 100.0
	if len(latencies) > 0 {
		var sum, sumSq float64
		for _, latency := range latencies {
			sum += latency
			if latency > res.MaxLatencyMs {
				res.MaxLatencyMs = latency
			}
		}
		res.AvgLatencyMs = sum / float64(len(latencies))
		for _, latency := range latencies {
			delta := latency - res.AvgLatencyMs
			sumSq += delta * delta
		}
		res.JitterMs = math.Sqrt(sumSq / float64(len(latencies)))
	}
	// Потеря всех пакетов тоже является аномалией, даже если успешных
	// замеров нет и jitter вычислить невозможно.
	res.IsThrottled = res.PacketLossPct > 15.0 || res.JitterMs > 30.0
	return res
}

// ============== OSINT ФУНКЦИИ ==============

func getReverseDNS(ip string, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	names, err := net.DefaultResolver.LookupAddr(ctx, ip)
	if err != nil || len(names) == 0 {
		return ""
	}
	return strings.TrimSuffix(names[0], ".")
}

func getGeoInfoAPI(ip string, timeout time.Duration) (country string, asn uint, asnOrg string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	endpoint := fmt.Sprintf("https://ipwho.is/%s", ip)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", 0, ""
	}
	resp, err := geoHTTPClient.Do(req)
	if err != nil {
		return "", 0, ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, ""
	}

	var result struct {
		Success    bool   `json:"success"`
		Country    string `json:"country"`
		Connection struct {
			ASN uint   `json:"asn"`
			Org string `json:"org"`
		} `json:"connection"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", 0, ""
	}
	if result.Success {
		return result.Country, result.Connection.ASN, result.Connection.Org
	}
	return "", 0, ""
}

func getWhoisInfo(ip string, timeout time.Duration) (netName, org string, isRKNInfra bool) {
	client := whois.NewClient().SetTimeout(timeout)
	raw, err := client.Whois(ip)
	if err != nil {
		return "", "", false
	}
	parsed, _ := whoisparser.Parse(raw)
	if parsed.Registrant != nil && parsed.Registrant.Organization != "" {
		org = parsed.Registrant.Organization
	}
	if m := whoisNetNamePattern.FindStringSubmatch(raw); len(m) > 1 {
		netName = strings.TrimSpace(m[1])
	}
	if m := whoisOrgNamePattern.FindStringSubmatch(raw); len(m) > 1 && org == "" {
		org = strings.TrimSpace(m[1])
	}

	lowerNetName, lowerOrg := strings.ToLower(netName), strings.ToLower(org)
	exclusions := []string{"mail.ru", "vk.com", "yandex", "google", "cloudflare", "amazon", "microsoft"}
	for _, exc := range exclusions {
		if strings.Contains(lowerOrg, exc) || strings.Contains(lowerNetName, exc) {
			return netName, org, false
		}
	}
	for _, kw := range []string{"rkn", "roskomnadzor", "reestr", "fgis", "dpi", "zapret", "erid"} {
		if strings.Contains(lowerNetName, kw) || strings.Contains(lowerOrg, kw) {
			isRKNInfra = true
			break
		}
	}
	return netName, org, isRKNInfra
}

// ============== ОСНОВНАЯ ЛОГИКА ==============

type probeConfig struct {
	timeout          time.Duration
	doRDNS           bool
	doWhois          bool
	testThrottle     bool
	testDPI          bool
	targetDomain     string
	controlDomain    string
	throttleSamples  int
	throttleInterval time.Duration

	// ctx stops a run: probes that have not finished are dropped, not reported.
	// A nil ctx means "never cancelled". A stage that is already running
	// finishes on its own timeout.
	ctx context.Context

	repeatMaxAttempts int
	repeatInterval    time.Duration
	repeatRateLimit   time.Duration
	repeatLimiter     <-chan time.Time
}

type tcpDialFunc func(context.Context, string, int, time.Duration) (net.Conn, error)

func dialTCPContext(ctx context.Context, ip string, port int, timeout time.Duration) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
}

func shouldRepeatTCPError(errType string) bool {
	switch errType {
	case "TIMEOUT", "HOST_UNREACH", "NET_UNREACH", "CONN_RESET", "CONN_ABORTED":
		return true
	default:
		return false
	}
}

func waitForRepeat(ctx context.Context, delay time.Duration, limiter <-chan time.Time) bool {
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}
	}
	if limiter == nil {
		return ctx.Err() == nil
	}
	select {
	case <-ctx.Done():
		return false
	case <-limiter:
		return true
	}
}

func probeTCPWithRetries(ctx context.Context, ip string, port int, cfg probeConfig, dial tcpDialFunc) (bool, float64, ErrorClassification, []models.Observation, bool) {
	maxAttempts := cfg.repeatMaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if maxAttempts > 3 {
		maxAttempts = 3
	}
	interval := cfg.repeatInterval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}

	var observations []models.Observation
	var lastError ErrorClassification
	var lastDuration float64
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			delay := interval
			for backoff := 2; backoff < attempt; backoff++ {
				delay *= 2
			}
			if !waitForRepeat(ctx, delay, cfg.repeatLimiter) {
				return false, lastDuration, lastError, observations, true
			}
		}
		startedAt := time.Now().UTC()
		started := time.Now()
		conn, err := dial(ctx, ip, port, cfg.timeout)
		duration := float64(time.Since(started).Microseconds()) / 1000
		lastDuration = duration
		if ctx.Err() != nil {
			if conn != nil {
				_ = conn.Close()
			}
			return false, lastDuration, lastError, observations, true
		}
		tcp := &models.TCPObservation{
			Destination: net.JoinHostPort(ip, strconv.Itoa(port)),
			Attempt:     attempt, Success: err == nil, ConnectMs: duration,
		}
		if err != nil {
			lastError = ClassifyErrorDetailed(err)
			tcp.ErrorType, tcp.ErrorCode = lastError.Type, lastError.Code
			tcp.ErrorStage, tcp.ErrorDetail, tcp.Error = "TCP_CONNECT", lastError.Detail, lastError.Type
		} else {
			lastError = ErrorClassification{}
			_ = conn.Close()
		}
		observations = append(observations, models.Observation{
			Protocol: "tcp", Direction: "outbound", StartedAt: startedAt,
			DurationMs: time.Since(startedAt).Milliseconds(), TCP: tcp,
		})
		if err == nil {
			return true, duration, ErrorClassification{}, observations, false
		}
		if attempt == maxAttempts || !shouldRepeatTCPError(lastError.Type) {
			break
		}
	}
	return false, lastDuration, lastError, observations, false
}

func probeIP(ip string, port int, cfg probeConfig) ProbeResult {
	ctx := cfg.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	canceled := func() ProbeResult {
		return ProbeResult{IP: ip, Port: port, ErrorType: errTypeCanceled, ErrorDetail: "Проверка прервана"}
	}
	res := ProbeResult{IP: ip, Port: port}
	totalStart := time.Now()

	// 1. Base TCP measurement with bounded retries for transient failures.
	alive, connectMs, classification, tcpObservations, wasCanceled := probeTCPWithRetries(ctx, ip, port, cfg, dialTCPContext)
	if wasCanceled {
		return canceled()
	}
	res.IsAlive = alive
	res.TCPHandshakeMs = connectMs
	res.Observations = tcpObservations
	if !alive {
		res.ErrorType, res.ErrorCode = classification.Type, classification.Code
		res.ErrorStage, res.ErrorDetail = "TCP_CONNECT", classification.Detail
	}

	// 2. Продвинутый анализ
	if res.IsAlive && port == 443 && cfg.testDPI && cfg.targetDomain != "" {
		res.DPI = analyzeDPI(ip, port, cfg.targetDomain, cfg.controlDomain, cfg.timeout)
	}
	if ctx.Err() != nil {
		return canceled()
	}

	if res.IsAlive && cfg.testThrottle {
		res.Throttle = detectThrottling(ip, port, cfg.throttleSamples, cfg.timeout, cfg.throttleInterval)
	}
	if ctx.Err() != nil {
		return canceled()
	}

	if res.IsAlive && (port == 80 || port == 443) && cfg.testDPI && cfg.targetDomain != "" {
		res.HTTPStatus, res.HTTPBlockPage = probeHTTP(httpAddress(ip), cfg.targetDomain, cfg.timeout)
	}
	if ctx.Err() != nil {
		return canceled()
	}

	// 3. OSINT (параллельно)
	var wg sync.WaitGroup
	if cfg.doRDNS {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res.ReverseDNS = getReverseDNS(ip, 1*time.Second)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		res.Country, res.ASN, res.ASNOrg = getGeoInfoAPI(ip, 1500*time.Millisecond)
	}()
	if cfg.doWhois {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res.WhoisNetName, res.WhoisOrg, res.IsRKNInfra = getWhoisInfo(ip, 3*time.Second)
		}()
	}
	wg.Wait()

	res.Observations = buildProbeObservations(res, ip, port)
	res.Verdict = overallVerdict(res)
	observed := time.Now().UTC()
	res.ObservedAt, res.MethodologyVersion = &observed, methodologyVersion
	res.TotalMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
	return res
}

// buildProbeObservations converts the measurements probeIP already performed
// into typed, protocol-specific observations. Only protocols that were actually
// exercised produce an observation; a TCP connect attempt always yields one.
func buildProbeObservations(res ProbeResult, ip string, port int) []models.Observation {
	started := time.Now().UTC()
	observations := append([]models.Observation(nil), res.Observations...)
	hasTCP := false
	for _, observation := range observations {
		if observation.TCP != nil {
			hasTCP = true
			break
		}
	}
	if !hasTCP {
		tcp := &models.TCPObservation{
			Destination: net.JoinHostPort(ip, strconv.Itoa(port)), Attempt: 1,
			Success: res.IsAlive, ConnectMs: res.TCPHandshakeMs,
			ErrorType: res.ErrorType, ErrorCode: res.ErrorCode,
			ErrorStage: res.ErrorStage, ErrorDetail: res.ErrorDetail,
		}
		if !res.IsAlive && res.ErrorDetail != "" {
			tcp.Error = res.ErrorType
		}
		observations = append(observations, models.Observation{
			Protocol: "tcp", Direction: "outbound", StartedAt: started, TCP: tcp,
		})
	}

	// Each TLS client/SNI profile is persisted independently. Failed
	// handshakes remain valid observations without negotiated parameters.
	for _, tlsResult := range res.DPI.TLSObservations {
		observation := tlsResult
		observations = append(observations, models.Observation{
			Protocol: "tls", Direction: "outbound", StartedAt: started,
			TLS: &observation,
		})
	}

	// HTTP was probed only for port 80/443 when DPI testing was enabled; the
	// result fields are zero when the request failed before a response.
	if res.HTTPStatus != 0 || res.HTTPBlockPage {
		observations = append(observations, models.Observation{
			Protocol: "http", Direction: "outbound", StartedAt: started,
			HTTP: &models.HTTPObservation{
				Method:  http.MethodGet,
				URL:     "http://" + httpAddress(ip),
				Status:  res.HTTPStatus,
				Headers: map[string]string{},
			},
		})
	}
	return observations
}

// ProbeTarget describes one IP and an optional per-target port.
// Port == 0 means that global -ports values should be used.
type ProbeTarget struct {
	IP   string
	Port int
}

type probeJob struct {
	ip   string
	port int
}

func parsePort(raw string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid TCP port %q: expected 1..65535", raw)
	}
	return port, nil
}

func parseProbeTarget(line string) (ProbeTarget, error) {
	line = strings.TrimSpace(line)
	if comment := strings.IndexByte(line, '#'); comment >= 0 {
		line = strings.TrimSpace(line[:comment])
	}
	if line == "" {
		return ProbeTarget{}, nil
	}

	fields := strings.Fields(line)
	var ip string
	var port int

	switch len(fields) {
	case 1:
		candidate := fields[0]
		if net.ParseIP(candidate) != nil {
			// Bare IPv6 is treated as an address. To specify its port, use
			// the unambiguous [IPv6]:PORT notation.
			ip = candidate // IPv4 or bare IPv6, no per-target port.
		} else {
			host, portText, err := net.SplitHostPort(candidate)
			if err != nil {
				return ProbeTarget{}, fmt.Errorf("invalid target %q: expected IP, IP PORT, or IP:PORT", line)
			}
			ip = host
			port, err = parsePort(portText)
			if err != nil {
				return ProbeTarget{}, err
			}
		}
	case 2:
		ip = fields[0]
		var err error
		port, err = parsePort(fields[1])
		if err != nil {
			return ProbeTarget{}, err
		}
	default:
		return ProbeTarget{}, fmt.Errorf("invalid target %q: too many fields", line)
	}

	parsedIP := net.ParseIP(ip)
	if parsedIP == nil {
		return ProbeTarget{}, fmt.Errorf("invalid IP address %q", ip)
	}
	return ProbeTarget{IP: parsedIP.String(), Port: port}, nil
}

func parsePortList(raw string) ([]int, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("port list is empty")
	}

	ports := make([]int, 0)
	seen := make(map[int]struct{})
	for _, item := range strings.Split(raw, ",") {
		port, err := parsePort(item)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[port]; ok {
			continue
		}
		seen[port] = struct{}{}
		ports = append(ports, port)
	}
	return ports, nil
}

func loadProbeTargets(filePath, ipsFlag string) ([]ProbeTarget, error) {
	var targets []ProbeTarget
	addLine := func(line string, lineNo int) error {
		target, err := parseProbeTarget(line)
		if err != nil {
			return fmt.Errorf("line %d: %w", lineNo, err)
		}
		if target.IP != "" {
			targets = append(targets, target)
		}
		return nil
	}

	if filePath != "" {
		file, err := os.Open(filePath)
		if err != nil {
			return nil, fmt.Errorf("open target file: %w", err)
		}
		defer file.Close()

		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			if err := addLine(scanner.Text(), lineNo); err != nil {
				return nil, err
			}
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("read target file: %w", err)
		}
	} else if strings.TrimSpace(ipsFlag) != "" {
		for i, item := range strings.Split(ipsFlag, ",") {
			if err := addLine(item, i+1); err != nil {
				return nil, err
			}
		}
	} else {
		return nil, fmt.Errorf("specify -file or -ips")
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("target list is empty")
	}
	return targets, nil
}

func expandProbeJobs(targets []ProbeTarget, defaultPorts []int) ([]probeJob, error) {
	jobs := make([]probeJob, 0, len(targets)*len(defaultPorts))
	for _, target := range targets {
		if target.Port != 0 {
			jobs = append(jobs, probeJob{ip: target.IP, port: target.Port})
			continue
		}
		if len(defaultPorts) == 0 {
			return nil, fmt.Errorf("no port specified for target %s and global port list is empty", target.IP)
		}
		for _, port := range defaultPorts {
			jobs = append(jobs, probeJob{ip: target.IP, port: port})
		}
	}
	return jobs, nil
}

// ============== CLI ==============

type ReportMetadata struct {
	Timestamp  string            `json:"timestamp"`
	Targets    int               `json:"targets"`
	Ports      []int             `json:"ports"`
	Config     map[string]string `json:"config"`
	DurationMs int64             `json:"duration_ms"`
	Anomalies  int               `json:"anomalies_count"`
}

type Report struct {
	Metadata  ReportMetadata `json:"metadata"`
	Results   []ProbeResult  `json:"results"`
	SpeedTest *SpeedTest     `json:"speed_test,omitempty"`
}

func main() {
	filePath := flag.String("file", "", "Файл со списком IP")
	ipsFlag := flag.String("ips", "", "IP через запятую")
	portsFlag := flag.String("ports", "443", "Порты через запятую")
	timeout := flag.Duration("timeout", 3*time.Second, "Таймаут")
	workers := flag.Int("workers", 20, "Пул горутин")
	repeatMaxAttempts := flag.Int("repeat-max-attempts", 2, "Максимум TCP-попыток для неопределённого результата")
	repeatInterval := flag.Duration("repeat-interval", 500*time.Millisecond, "Интервал между повторами с backoff")
	repeatRateLimit := flag.Duration("repeat-rate-limit", 20*time.Millisecond, "Минимальный глобальный интервал между повторами")

	testThrottle := flag.Bool("throttle", false, "Анализ замедления")
	throttleSamples := flag.Int("throttle-samples", 5, "Количество последовательных TCP-замеров")
	throttleInterval := flag.Duration("throttle-interval", 50*time.Millisecond, "Интервал между TCP-замерами")
	testDPI := flag.Bool("dpi", false, "Анализ DPI через uTLS и SNI")
	targetDomain := flag.String("domain", "", "Целевой домен для DPI-теста")

	controlDomain := flag.String("control-domain", "example.com", "Контрольный SNI для сравнения")
	speedURL := flag.String("speed-url", "", "URL для замера скорости (проверяемый)")
	speedControlURL := flag.String("speed-control-url", "", "URL для замера скорости (контрольный)")
	speedBytes := flag.Int64("speed-bytes", 2<<20, "Сколько байт скачивать при замере скорости")
	speedTimeout := flag.Duration("speed-timeout", 15*time.Second, "Таймаут одного замера скорости")
	doRDNS := flag.Bool("rdns", true, "Reverse DNS")
	doWhois := flag.Bool("whois", false, "Whois запрос")
	journalPath := flag.String("jsonl", "", "Журнал JSONL: дописывать результаты и продолжать прерванный запуск")
	outputFile := flag.String("o", "", "Путь к JSON-файлу для сохранения отчёта")
	flag.Parse()

	targets, err := loadProbeTargets(*filePath, *ipsFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка списка целей: %v\n", err)
		os.Exit(1)
	}

	if *testDPI && strings.TrimSpace(*targetDomain) == "" {
		fmt.Fprintln(os.Stderr, "Ошибка: для флага -dpi необходимо указать -domain")
		os.Exit(1)
	}
	if *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "Ошибка: -timeout должен быть больше нуля")
		os.Exit(1)
	}
	if *workers < 1 {
		fmt.Fprintln(os.Stderr, "Ошибка: -workers должен быть больше нуля")
		os.Exit(1)
	}
	if *repeatMaxAttempts < 1 || *repeatMaxAttempts > 3 {
		fmt.Fprintln(os.Stderr, "Ошибка: -repeat-max-attempts должен быть в диапазоне 1..3")
		os.Exit(1)
	}
	if *repeatInterval < 100*time.Millisecond || *repeatInterval > 5*time.Second {
		fmt.Fprintln(os.Stderr, "Ошибка: -repeat-interval должен быть в диапазоне 100ms..5s")
		os.Exit(1)
	}
	if *repeatRateLimit < time.Millisecond || *repeatRateLimit > time.Second {
		fmt.Fprintln(os.Stderr, "Ошибка: -repeat-rate-limit должен быть в диапазоне 1ms..1s")
		os.Exit(1)
	}
	if *testThrottle && *throttleSamples < 1 {
		fmt.Fprintln(os.Stderr, "Ошибка: -throttle-samples должен быть больше нуля")
		os.Exit(1)
	}
	if *throttleInterval < 0 {
		fmt.Fprintln(os.Stderr, "Ошибка: -throttle-interval не может быть отрицательным")
		os.Exit(1)
	}

	var ports []int
	if strings.TrimSpace(*portsFlag) != "" {
		ports, err = parsePortList(*portsFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Ошибка списка портов: %v\n", err)
			os.Exit(1)
		}
	}
	jobsList, err := expandProbeJobs(targets, ports)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка формирования проверок: %v\n", err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "🔍 Анализ %d целей, %d сетевых проверок\n", len(targets), len(jobsList))
	if *testDPI {
		fmt.Fprintf(os.Stderr, "🛡  DPI-анализ: std lib vs uTLS (Chrome 120) для домена: %s\n", *targetDomain)
	}
	if *testThrottle {
		fmt.Fprintf(os.Stderr, "📉 Анализ троттлинга: %d замеров, интервал %s\n", *throttleSamples, *throttleInterval)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var repeatLimiter <-chan time.Time
	if *repeatMaxAttempts > 1 {
		repeatTicker := time.NewTicker(*repeatRateLimit)
		defer repeatTicker.Stop()
		repeatLimiter = repeatTicker.C
	}
	cfg := probeConfig{
		ctx:               ctx,
		repeatMaxAttempts: *repeatMaxAttempts,
		repeatInterval:    *repeatInterval,
		repeatRateLimit:   *repeatRateLimit,
		repeatLimiter:     repeatLimiter,
		timeout:           *timeout,
		doRDNS:            *doRDNS,
		doWhois:           *doWhois,
		testThrottle:      *testThrottle,
		testDPI:           *testDPI,
		targetDomain:      *targetDomain,
		controlDomain:     *controlDomain,
		throttleSamples:   *throttleSamples,
		throttleInterval:  *throttleInterval,
	}

	jobs := make(chan probeJob, *workers)
	results := make(chan ProbeResult, *workers)
	var wg sync.WaitGroup
	startTime := time.Now()

	expectedResults := len(jobsList)
	var allResults []ProbeResult
	var jr *journal
	if *journalPath != "" {
		stored, opened, err := openJournal(*journalPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Ошибка журнала: %v\n", err)
			os.Exit(1)
		}
		jr = opened
		defer jr.close()
		allResults, jobsList = pendingJobs(jobsList, stored)
	}

	// Фиксированный пул: количество горутин не зависит от числа IP × портов.
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				results <- probeIP(job.ip, job.port, cfg)
			}
		}()
	}
	go func() {
		defer func() {
			close(jobs)
			wg.Wait()
			close(results)
		}()
		for _, job := range jobsList {
			select {
			case jobs <- job:
			case <-ctx.Done():
				return
			}
		}
	}()

	for result := range results {
		if result.ErrorType == errTypeCanceled {
			// Not a measurement: keep it out of the journal and the report.
			continue
		}
		if jr != nil {
			if err := jr.append(result); err != nil {
				fmt.Fprintf(os.Stderr, "Ошибка журнала: %v\n", err)
				os.Exit(1)
			}
		}
		allResults = append(allResults, result)
	}

	if len(allResults) < expectedResults {
		// Interrupted. The journal holds every finished probe, so the run can
		// be resumed; a partial report would pass for a complete one.
		fmt.Fprintf(os.Stderr, "⚠️  Запуск прерван: выполнено %d из %d проверок, отчёт не записан\n", len(allResults), expectedResults)
		if jr != nil {
			jr.close()
		}
		stop()
		os.Exit(exitInterrupted)
	}

	var speed *SpeedTest
	if *speedURL != "" && *speedControlURL != "" {
		speed = runSpeedTest(publicOnlyClient(), *speedURL, *speedControlURL, *speedBytes, *speedTimeout)
	}

	duration := time.Since(startTime)

	// Вывод таблицы в stdout
	printReport(allResults, *testDPI, *testThrottle)
	if speed != nil {
		fmt.Printf("  Скорость: цель %.0f кбит/с, контроль %.0f кбит/с, замедление: %t %s\n",
			speed.TargetKbps, speed.ControlKbps, speed.Throttled, speed.Error)
	}

	// Сохранение в JSON-файл, если указан путь
	if *outputFile != "" {
		report := Report{
			Metadata: ReportMetadata{
				Timestamp: startTime.UTC().Format(time.RFC3339Nano),
				Targets:   len(targets),
				Ports:     ports,
				Config: buildRunConfig(runSettings{
					probe: cfg, workers: *workers, ports: ports,
					speedURL: *speedURL, speedControlURL: *speedControlURL,
					speedBytes: *speedBytes, speedTimeout: *speedTimeout,
				}),
				DurationMs: duration.Milliseconds(),
				Anomalies:  countAnomalies(allResults),
			},
			Results:   allResults,
			SpeedTest: speed,
		}
		if err := saveJSONToFile(report, *outputFile); err != nil {
			fmt.Fprintf(os.Stderr, "❌ Ошибка сохранения JSON: %v\n", err)
		} else {
			fmt.Fprintf(os.Stderr, "💾 Отчёт сохранён: %s\n", *outputFile)
		}
	}

	fmt.Fprintf(os.Stderr, "\n⏱  Всего: %v\n", duration.Round(time.Millisecond))
}

func countAnomalies(results []ProbeResult) int {
	count := 0
	for _, r := range results {
		if (r.Verdict != "" && r.Verdict != VerdictOK) || !r.IsAlive || r.DPI.TLSClientBehaviorDiff || r.DPI.SNIBehaviorDiff ||
			r.DPI.AllHandshakesFailed || r.Throttle.IsThrottled || r.IsRKNInfra {
			count++
		}
	}
	return count
}

func saveJSONToFile(report Report, path string) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// ============== ВЫВОД ==============

// visibleLength возвращает длину строки без учёта ANSI escape кодов
func visibleLength(s string) int {
	clean := ansiEscapePattern.ReplaceAllString(s, "")
	return len([]rune(clean))
}

// padRight дополняет строку пробелами до нужной видимой длины
func padRight(s string, width int) string {
	vis := visibleLength(s)
	if vis >= width {
		return s
	}
	return s + strings.Repeat(" ", width-vis)
}

func printReport(results []ProbeResult, showDPI, showThrottle bool) {
	// ===== СВОДНАЯ ТАБЛИЦА =====
	fmt.Println()
	fmt.Println("\033[1;36m═══════════════════════════════════════════════════════════════════════════════════\033[0m")
	fmt.Println("\033[1;36m  СВОДНЫЙ ОТЧЁТ ПО ДОСТУПНОСТИ И СЕТЕВЫМ НАБЛЮДЕНИЯМ\033[0m")
	fmt.Println("\033[1;36m═══════════════════════════════════════════════════════════════════════════════════\033[0m")
	fmt.Println()

	// Заголовки колонок (без ANSI, чтобы ширина была предсказуемой)
	fmt.Printf(" %-15s │ %-4s │ %-5s │ %-8s │ %-28s │ %s\n",
		"IP", "PORT", "STATE", "TCP LAT", "DIAGNOSIS", "OSINT")
	fmt.Println(strings.Repeat("─", 15) + "─┼─" + strings.Repeat("─", 4) +
		"─┼─" + strings.Repeat("─", 5) + "─┼─" + strings.Repeat("─", 8) +
		"─┼─" + strings.Repeat("─", 28) + "─┼─" + strings.Repeat("─", 30))

	for _, r := range results {
		// STATE
		var state string
		if r.IsAlive {
			state = "\033[32m● UP\033[0m"
		} else {
			state = "\033[31m● DOWN\033[0m"
		}

		// LATENCY
		latency := fmt.Sprintf("%.1f ms", r.TCPHandshakeMs)

		// DIAGNOSIS
		diag := buildDiagnosis(r, showDPI, showThrottle)

		// OSINT
		osint := buildOSINT(r)

		fmt.Printf(" %-15s │ %-4d │ %s │ %s │ %s │ %s\n",
			r.IP,
			r.Port,
			padRight(state, 13),
			padRight(latency, 8),
			padRight(diag, 70),
			padRight(osint, 60),
		)
	}

	// ===== ДЕТАЛЬНЫЕ КАРТОЧКИ ДЛЯ АНОМАЛИЙ =====
	anomalies := filterAnomalies(results)
	if len(anomalies) > 0 {
		fmt.Println()
		fmt.Println("\033[1;33m═══════════════════════════════════════════════════════════════════════════════════\033[0m")
		fmt.Printf("\033[1;33m  ⚠  РЕЗУЛЬТАТОВ ДЛЯ ДОПОЛНИТЕЛЬНОЙ ПРОВЕРКИ: %d\033[0m\n", len(anomalies))
		fmt.Println("\033[1;33m═══════════════════════════════════════════════════════════════════════════════════\033[0m")

		for _, r := range anomalies {
			printAnomalyCard(r, showDPI, showThrottle)
		}
	}

	// ===== СТАТИСТИКА =====
	printStats(results)
}

func buildDiagnosis(r ProbeResult, showDPI, showThrottle bool) string {
	parts := []string{}

	if !r.IsAlive {
		parts = append(parts, fmt.Sprintf("\033[31m%s\033[0m", r.ErrorType))
	} else if showDPI && r.DPI.AllHandshakesFailed {
		parts = append(parts, "\033[31mTLS-FAIL\033[0m")
	} else {
		parts = append(parts, "\033[32mOK\033[0m")
	}

	if showDPI {
		if r.DPI.TLSClientBehaviorDiff {
			parts = append(parts, "\033[33m[TLS-CLIENT-DIFF]\033[0m")
		}
		if r.DPI.SNIBehaviorDiff {
			parts = append(parts, "\033[36m[SNI-BEHAVIOR-DIFF]\033[0m")
		}
	}

	if showThrottle && r.Throttle.IsThrottled {
		parts = append(parts, fmt.Sprintf("\033[35m[THRTL J=%.0f L=%.0f%%]\033[0m",
			r.Throttle.JitterMs, r.Throttle.PacketLossPct))
	}

	if r.Verdict != "" && r.Verdict != VerdictOK && r.IsAlive {
		parts = append(parts, r.Verdict)
	}

	if r.IsRKNInfra {
		parts = append(parts, "\033[41;37m[RKN-INFRA]\033[0m")
	}

	return strings.Join(parts, " ")
}

func buildOSINT(r ProbeResult) string {
	parts := []string{}
	if r.Country != "" {
		parts = append(parts, fmt.Sprintf("\033[34m%s\033[0m", r.Country))
	}
	if r.ASN > 0 {
		parts = append(parts, fmt.Sprintf("AS%d", r.ASN))
	}
	if r.ReverseDNS != "" {
		parts = append(parts, fmt.Sprintf("\033[36m%s\033[0m", r.ReverseDNS))
	}
	return strings.Join(parts, " · ")
}

func filterAnomalies(results []ProbeResult) []ProbeResult {
	var out []ProbeResult
	for _, r := range results {
		if (r.Verdict != "" && r.Verdict != VerdictOK) || !r.IsAlive || r.DPI.TLSClientBehaviorDiff || r.DPI.SNIBehaviorDiff ||
			r.DPI.AllHandshakesFailed || r.Throttle.IsThrottled || r.IsRKNInfra {
			out = append(out, r)
		}
	}
	return out
}

func printAnomalyCard(r ProbeResult, showDPI, showThrottle bool) {
	fmt.Println()
	fmt.Printf("  \033[1;37m┌─ %s:%d\033[0m\n", r.IP, r.Port)

	// Базовая информация
	if r.Country != "" || r.ASN > 0 {
		fmt.Printf("  \033[1;37m│\033[0m  \033[2mЛокация:\033[0m %s AS%d (%s)\n",
			r.Country, r.ASN, r.ASNOrg)
	}
	if r.ReverseDNS != "" {
		fmt.Printf("  \033[1;37m│\033[0m  \033[2mPTR:\033[0m      %s\n", r.ReverseDNS)
	}
	if r.WhoisOrg != "" {
		fmt.Printf("  \033[1;37m│\033[0m  \033[2mОрганизация:\033[0m %s\n", r.WhoisOrg)
	}

	// Диагноз
	fmt.Printf("  \033[1;37m│\033[0m\n")
	fmt.Printf("  \033[1;37m│\033[0m  \033[1;33mДиагноз:\033[0m %s\n", buildDiagnosis(r, showDPI, showThrottle))

	// DPI observations: a difference is not proof of traffic filtering.
	if showDPI && (r.DPI.TLSClientBehaviorDiff || r.DPI.SNIBehaviorDiff) {
		fmt.Printf("  \033[1;37m│\033[0m\n")
		fmt.Printf("  \033[1;37m│\033[0m  \033[1;33mНаблюдения DPI (не доказательство блокировки):\033[0m\n")
		if r.DPI.TLSClientBehaviorDiff {
			fmt.Printf("  \033[1;37m│\033[0m    • Результаты TLS handshake различаются для stdlib и uTLS.\n")
		}
		if r.DPI.SNIBehaviorDiff {
			fmt.Printf("  \033[1;37m│\033[0m    • Результаты TLS handshake различаются при наличии и отсутствии SNI.\n")
		}
	}

	// Детали троттлинга
	if showThrottle && r.Throttle.IsThrottled {
		fmt.Printf("  \033[1;37m│\033[0m\n")
		fmt.Printf("  \033[1;37m│\033[0m  \033[1;35mШейпинг:\033[0m\n")
		fmt.Printf("  \033[1;37m│\033[0m    • Средняя задержка: %.1f ms (макс: %.1f ms)\n",
			r.Throttle.AvgLatencyMs, r.Throttle.MaxLatencyMs)
		fmt.Printf("  \033[1;37m│\033[0m    • Jitter: %.1f ms | Потери: %.0f%%\n",
			r.Throttle.JitterMs, r.Throttle.PacketLossPct)
		fmt.Printf("  \033[1;37m│\033[0m      → Обход: QUIC/HTTP3, VLESS Reality, обфускация\n")
	}

	// Рекомендация по обходу
	fmt.Printf("  \033[1;37m│\033[0m\n")
	fmt.Printf("  \033[1;37m└─\033[0m  \033[1;32mРекомендация:\033[0m %s\n", recommendNextStep(r))
}

func recommendNextStep(r ProbeResult) string {
	if !r.IsAlive {
		return fmt.Sprintf("Хост недоступен (%s). Проверить маршрут, ACL и состояние удалённого порта", r.ErrorType)
	}
	if r.DPI.AllHandshakesFailed {
		return "TCP открыт, но ни один TLS handshake не прошёл: проверить, есть ли TLS на порту, и повторить из другой сети"
	}
	if r.DPI.TLSClientBehaviorDiff || r.DPI.SNIBehaviorDiff {
		return "Повторить тест с нескольких сетей и проверить TLS-сертификат/виртуальный хост; различие само по себе не доказывает блокировку"
	}
	if r.Throttle.IsThrottled {
		return "Повторить серию измерений в другое время и сравнить с контрольным адресом"
	}
	return "Явных проблем в выполненных проверках не обнаружено"
}

func printStats(results []ProbeResult) {
	total := len(results)
	up := 0
	down := 0
	tlsClientDiff := 0
	sniBehaviorDiff := 0
	throttled := 0

	for _, r := range results {
		if r.IsAlive {
			up++
		} else {
			down++
		}
		if r.DPI.TLSClientBehaviorDiff {
			tlsClientDiff++
		}
		if r.DPI.SNIBehaviorDiff {
			sniBehaviorDiff++
		}
		if r.Throttle.IsThrottled {
			throttled++
		}
	}

	var upPct, downPct float64
	if total > 0 {
		upPct = float64(up) / float64(total) * 100
		downPct = float64(down) / float64(total) * 100
	}

	fmt.Println()
	fmt.Println("\033[1;36m═══════════════════════════════════════════════════════════════════════════════════\033[0m")
	fmt.Println("\033[1;36m  СТАТИСТИКА\033[0m")
	fmt.Println("\033[1;36m═══════════════════════════════════════════════════════════════════════════════════\033[0m")
	fmt.Printf("  Всего проверок:  %d\n", total)
	fmt.Printf("  \033[32mДоступно (UP):\033[0m   %d  (%.0f%%)\n", up, upPct)
	fmt.Printf("  \033[31mНедоступно:\033[0m      %d  (%.0f%%)\n", down, downPct)
	fmt.Println()
	fmt.Printf("  \033[33mTLS client behavior diff:\033[0m %d\n", tlsClientDiff)
	fmt.Printf("  \033[36mSNI behavior diff:\033[0m        %d\n", sniBehaviorDiff)
	fmt.Printf("  \033[35mThrottled:\033[0m                %d\n", throttled)
	fmt.Println()
}
