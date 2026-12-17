package models

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	MaxScanJobTargets = 10000
	MaxScanJobPorts   = 32
	MaxScanJobChecks  = 50000
	MaxDNSRecords     = 100
)

// ScanJobSpec is an immutable, server-approved scan description delivered to an agent.
// Targets are IP literals, optionally followed by a per-target TCP port. Agents never execute arbitrary URLs or shell commands.
type ScanJobSpec struct {
	// Kind selects the measurement. Empty means ProbeKindTCPTLS and is not
	// serialized, so jobs created before the field existed are unchanged.
	Kind             string   `json:"kind,omitempty"`
	DNSQueryName     string   `json:"dns_query_name,omitempty"`
	DNSQueryType     string   `json:"dns_query_type,omitempty"`
	DNSResolver      string   `json:"dns_resolver,omitempty"`
	DNSRecursion     bool     `json:"dns_recursion"`
	DNSTCP           bool     `json:"dns_tcp"`
	Profile          string   `json:"profile"`
	Targets          []string `json:"targets"`
	Ports            []int    `json:"ports"`
	Domain           string   `json:"domain,omitempty"`
	ControlDomain    string   `json:"control_domain,omitempty"`
	SpeedURL         string   `json:"speed_url,omitempty"`
	SpeedControlURL  string   `json:"speed_control_url,omitempty"`
	Timeout          string   `json:"timeout"`
	Workers          int      `json:"workers"`
	DoDPI            bool     `json:"do_dpi"`
	DoThrottle       bool     `json:"do_throttle"`
	DoRDNS           bool     `json:"do_rdns"`
	DoWhois          bool     `json:"do_whois"`
	ThrottleSamples  int      `json:"throttle_samples"`
	ThrottleInterval string   `json:"throttle_interval"`
	RunTimeout       string   `json:"run_timeout"`
}

// ScanJob is a leased unit of work returned to one authenticated agent.
type ScanJob struct {
	ID             string      `json:"id"`
	Spec           ScanJobSpec `json:"spec"`
	Attempt        int         `json:"attempt"`
	LeaseExpiresAt time.Time   `json:"lease_expires_at"`
}

type AgentJobsResponse struct {
	Jobs []ScanJob `json:"jobs"`
}

type JobStartRequest struct {
	Attempt int `json:"attempt"`
}

type JobFailureRequest struct {
	Attempt int    `json:"attempt"`
	Error   string `json:"error"`
}

type JobCompletionResponse struct {
	Accepted  bool `json:"accepted"`
	Duplicate bool `json:"duplicate,omitempty"`
}

// ParseScanTarget normalizes an IP target accepted by ip_checker: IP, "IP PORT",
// IPv4:PORT, or [IPv6]:PORT. It returns a normalized target-file line.
func ParseScanTarget(raw string) (string, error) {
	line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
	if line == "" {
		return "", nil
	}
	fields := strings.Fields(line)
	var ipText string
	var port int
	switch len(fields) {
	case 1:
		if net.ParseIP(fields[0]) != nil {
			ipText = fields[0]
		} else {
			host, portText, err := net.SplitHostPort(fields[0])
			if err != nil {
				return "", fmt.Errorf("invalid target %q: expected IP, IP PORT, or IP:PORT", line)
			}
			ipText = host
			port, err = strconv.Atoi(portText)
			if err != nil || port < 1 || port > 65535 {
				return "", fmt.Errorf("invalid TCP port %q", portText)
			}
		}
	case 2:
		ipText = fields[0]
		var err error
		port, err = strconv.Atoi(fields[1])
		if err != nil || port < 1 || port > 65535 {
			return "", fmt.Errorf("invalid TCP port %q", fields[1])
		}
	default:
		return "", fmt.Errorf("invalid target %q: too many fields", line)
	}
	ip := net.ParseIP(ipText)
	if ip == nil {
		return "", fmt.Errorf("invalid IP address %q", ipText)
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return "", fmt.Errorf("target %q must be a public unicast IP address", ipText)
	}
	if port > 0 {
		return fmt.Sprintf("%s %d", ip.String(), port), nil
	}
	return ip.String(), nil
}

func (s ScanJobSpec) Validate() error {
	if s.EffectiveKind() == ProbeKindDNS {
		if !validDNSName(s.DNSQueryName) {
			return fmt.Errorf("dns_query_name must be a valid domain name")
		}
		if !validDNSQueryType(s.DNSQueryType) {
			return fmt.Errorf("dns_query_type must be A, AAAA, CNAME, NS, MX, TXT or SOA")
		}
		resolver := net.ParseIP(strings.TrimSpace(s.DNSResolver))
		if resolver == nil || resolver.IsUnspecified() || resolver.IsMulticast() || resolver.IsLinkLocalUnicast() {
			return fmt.Errorf("dns_resolver must be a unicast IP address")
		}
		if len(s.Targets) != 0 || len(s.Ports) != 0 {
			return fmt.Errorf("dns jobs must not set targets or ports")
		}
		// Timeout bounds the single query; RunTimeout bounds the job lease.
		// Both are parsed by the agent before dispatch, so validate them here.
		timeout, err := time.ParseDuration(s.Timeout)
		if err != nil || timeout < 100*time.Millisecond || timeout > 30*time.Second {
			return fmt.Errorf("timeout must be between 100ms and 30s")
		}
		runTimeout, err := time.ParseDuration(s.RunTimeout)
		if err != nil || runTimeout < time.Minute || runTimeout > 45*time.Minute {
			return fmt.Errorf("run_timeout must be between 1m and 45m")
		}
		return nil
	}
	if s.DNSQueryName != "" || s.DNSQueryType != "" || s.DNSResolver != "" || s.DNSRecursion || s.DNSTCP {
		return fmt.Errorf("dns options require kind=dns")
	}
	if kind := s.EffectiveKind(); !IsKnownProbeKind(kind) {
		return fmt.Errorf("unsupported probe kind %q", s.Kind)
	}
	s.Profile = strings.ToLower(strings.TrimSpace(s.Profile))
	switch s.Profile {
	case "quick", "standard", "full":
	default:
		return fmt.Errorf("profile must be quick, standard or full")
	}
	if len(s.Targets) == 0 || len(s.Targets) > MaxScanJobTargets {
		return fmt.Errorf("targets count must be between 1 and %d", MaxScanJobTargets)
	}
	seenTargets := make(map[string]map[int]struct{}, len(s.Targets))
	checks := 0
	for _, rawTarget := range s.Targets {
		normalized, err := ParseScanTarget(rawTarget)
		if err != nil {
			return err
		}
		if normalized == "" {
			return fmt.Errorf("target must not be empty")
		}
		fields := strings.Fields(normalized)
		ip := fields[0]
		port := 0
		if len(fields) == 2 {
			port, _ = strconv.Atoi(fields[1])
		}
		ports, ok := seenTargets[ip]
		if !ok {
			ports = make(map[int]struct{})
			seenTargets[ip] = ports
		}
		if _, duplicate := ports[port]; duplicate {
			return fmt.Errorf("duplicate target %q", normalized)
		}
		if _, hasDefault := ports[0]; hasDefault || (port == 0 && len(ports) > 0) {
			return fmt.Errorf("target %q overlaps another target entry for the same IP", normalized)
		}
		ports[port] = struct{}{}
		if port > 0 {
			checks++
		} else {
			checks += len(s.Ports)
		}
	}
	if len(s.Ports) == 0 || len(s.Ports) > MaxScanJobPorts {
		return fmt.Errorf("ports count must be between 1 and %d", MaxScanJobPorts)
	}
	seenPorts := make(map[int]struct{}, len(s.Ports))
	for _, port := range s.Ports {
		if port < 1 || port > 65535 {
			return fmt.Errorf("port %d is outside 1..65535", port)
		}
		if _, ok := seenPorts[port]; ok {
			return fmt.Errorf("duplicate port %d", port)
		}
		seenPorts[port] = struct{}{}
	}
	if checks > MaxScanJobChecks {
		return fmt.Errorf("job exceeds %d target/port checks", MaxScanJobChecks)
	}
	if s.Workers < 1 || s.Workers > 256 {
		return fmt.Errorf("workers must be between 1 and 256")
	}
	timeout, err := time.ParseDuration(s.Timeout)
	if err != nil || timeout < 250*time.Millisecond || timeout > 30*time.Second {
		return fmt.Errorf("timeout must be between 250ms and 30s")
	}
	runTimeout, err := time.ParseDuration(s.RunTimeout)
	if err != nil || runTimeout < time.Minute || runTimeout > 45*time.Minute {
		return fmt.Errorf("run_timeout must be between 1m and 45m")
	}
	if s.DoDPI {
		domain := strings.TrimSpace(s.Domain)
		if domain == "" || strings.ContainsAny(domain, "/\\\r\n\t ") {
			return fmt.Errorf("domain is required for DPI and must be a hostname")
		}
	}
	if s.ControlDomain != "" && strings.ContainsAny(s.ControlDomain, "/\\\r\n\t ") {
		return fmt.Errorf("control_domain must be a hostname")
	}
	if (s.SpeedURL == "") != (s.SpeedControlURL == "") {
		return fmt.Errorf("speed_url and speed_control_url must be set together")
	}
	for _, raw := range []string{s.SpeedURL, s.SpeedControlURL} {
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("speed URLs must be absolute http or https URLs")
		}
	}
	if s.DoThrottle {
		if s.ThrottleSamples < 1 || s.ThrottleSamples > 10 {
			return fmt.Errorf("throttle_samples must be between 1 and 10")
		}
		interval, err := time.ParseDuration(s.ThrottleInterval)
		if err != nil || interval < 0 || interval > time.Second {
			return fmt.Errorf("throttle_interval must be between 0 and 1s")
		}
	}
	return nil
}

func validDNSName(name string) bool {
	if len(name) == 0 || len(name) > 253 || strings.HasSuffix(name, ".") {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func validDNSQueryType(kind string) bool {
	switch strings.ToUpper(kind) {
	case "A", "AAAA", "CNAME", "NS", "MX", "TXT", "SOA":
		return true
	}
	return false
}

func (s ScanJobSpec) validateDNSResults(results []ProbeResult) error {
	if len(results) != 1 {
		return fmt.Errorf("dns job requires exactly one result")
	}
	r := results[0]
	resolver := net.ParseIP(strings.TrimSpace(s.DNSResolver))
	if resolver == nil || r.IP != resolver.String() || r.Port != 53 {
		return fmt.Errorf("dns result target does not match resolver:53")
	}
	if r.IsAlive || r.TotalMs < 0 || r.TotalMs > 120000 || len(r.Observations) != 1 {
		return fmt.Errorf("dns result is incomplete or invalid")
	}
	o := r.Observations[0]
	d := o.DNS
	if o.Protocol != "dns" || d == nil || d.Type != strings.ToUpper(s.DNSQueryType) || !strings.EqualFold(d.Name, s.DNSQueryName) || d.Resolver != resolver.String() || d.TimingMs < 0 || len(d.Answers) > MaxDNSRecords {
		return fmt.Errorf("dns observation does not match assigned query")
	}
	if d.Error == "" && d.ResponseCode == "" {
		return fmt.Errorf("dns observation must record response code or error")
	}
	for _, a := range d.Answers {
		if strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Value) == "" || a.TTL < 0 {
			return fmt.Errorf("dns answer is incomplete")
		}
	}
	return nil
}

type scanResultKey struct {
	ip   string
	port int
}

// ValidateResults ensures an agent report contains exactly the IP/port pairs
// assigned by this immutable job specification. It rejects missing, extra,
// duplicate, malformed and non-finite measurements before persistence.
func (s ScanJobSpec) ValidateResults(results []ProbeResult) error {
	if err := s.Validate(); err != nil {
		return fmt.Errorf("invalid job specification: %w", err)
	}
	if s.EffectiveKind() == ProbeKindDNS {
		return s.validateDNSResults(results)
	}
	expected := make(map[scanResultKey]struct{})
	for _, raw := range s.Targets {
		normalized, err := ParseScanTarget(raw)
		if err != nil {
			return err
		}
		fields := strings.Fields(normalized)
		ip := fields[0]
		if len(fields) == 2 {
			port, _ := strconv.Atoi(fields[1])
			expected[scanResultKey{ip: ip, port: port}] = struct{}{}
			continue
		}
		for _, port := range s.Ports {
			expected[scanResultKey{ip: ip, port: port}] = struct{}{}
		}
	}
	if len(results) != len(expected) {
		return fmt.Errorf("report has %d results; job requires exactly %d", len(results), len(expected))
	}
	seen := make(map[scanResultKey]struct{}, len(results))
	for index, result := range results {
		ip := net.ParseIP(strings.TrimSpace(result.IP))
		if ip == nil || result.Port < 1 || result.Port > 65535 {
			return fmt.Errorf("result %d has an invalid IP or port", index)
		}
		key := scanResultKey{ip: ip.String(), port: result.Port}
		if _, ok := expected[key]; !ok {
			return fmt.Errorf("result %d contains an IP/port pair not present in the job", index)
		}
		if _, ok := seen[key]; ok {
			return fmt.Errorf("result %d duplicates an IP/port pair", index)
		}
		seen[key] = struct{}{}
		for field, value := range map[string]float64{
			"tcp_handshake_ms": result.TCPHandshakeMs,
			"total_ms":         result.TotalMs,
			"throttle_avg_ms":  result.Throttle.AvgLatencyMs,
			"throttle_max_ms":  result.Throttle.MaxLatencyMs,
			"throttle_jitter":  result.Throttle.JitterMs,
			"packet_loss_pct":  result.Throttle.PacketLossPct,
		} {
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
				return fmt.Errorf("result %d has invalid %s", index, field)
			}
		}
		if result.Throttle.PacketLossPct > 100 {
			return fmt.Errorf("result %d has packet loss above 100%%", index)
		}
		if err := result.Validate(); err != nil {
			return fmt.Errorf("result %d has invalid observations: %w", index, err)
		}
	}
	return nil
}
