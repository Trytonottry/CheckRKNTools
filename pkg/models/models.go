package models

import "time"

// ============== DPI и Throttle Analysis ==============

// DPIAnalysis — результаты анализа DPI (Deep Packet Inspection)
type DPIAnalysis struct {
	BlockedByIP           bool   `json:"blocked_by_ip"`
	BlockedBySNI          bool   `json:"blocked_by_sni"`
	Fingerprinted         bool   `json:"fingerprinted"`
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
}

// ThrottleAnalysis — результаты анализа троттлинга
type ThrottleAnalysis struct {
	IsThrottled   bool    `json:"is_throttled"`
	AvgLatencyMs  float64 `json:"avg_latency_ms"`
	MaxLatencyMs  float64 `json:"max_latency_ms"`
	JitterMs      float64 `json:"jitter_ms"`
	PacketLossPct float64 `json:"packet_loss_pct"`
	RequestCount  int     `json:"request_count"`
}

// ============== Единая структура наблюдений (Этап 2) ==============

// Observation — единое наблюдение за любым протоколом
type Observation struct {
	Protocol   string    `json:"protocol"`  // tcp, tls, http, dns, udp, stream, icmp
	Direction  string    `json:"direction"` // outbound, inbound, internal
	StartedAt  time.Time `json:"started_at"`
	DurationMs int64     `json:"duration_ms,omitempty"`

	// Один и только один из этих полей
	TCP    *TCPObservation    `json:"tcp,omitempty"`
	TLS    *TLObservation     `json:"tls,omitempty"`
	HTTP   *HTTPObservation   `json:"http,omitempty"`
	DNS    *DNSObservation    `json:"dns,omitempty"`
	UDP    *UDPObservation    `json:"udp,omitempty"`
	Stream *StreamObservation `json:"stream,omitempty"`
	ICMP   *ICMPObservation   `json:"icmp,omitempty"`
}

func (o Observation) Validate() error {
	if o.Protocol == "" {
		return &ValidationError{Field: "protocol", Message: "required"}
	}
	if o.Direction == "" {
		return &ValidationError{Field: "direction", Message: "required"}
	}
	protocolCount := 0
	if o.TCP != nil {
		protocolCount++
		if err := o.TCP.Validate(); err != nil {
			return err
		}
	}
	if o.TLS != nil {
		protocolCount++
		if err := o.TLS.Validate(); err != nil {
			return err
		}
	}
	if o.HTTP != nil {
		protocolCount++
		if err := o.HTTP.Validate(); err != nil {
			return err
		}
	}
	if o.DNS != nil {
		protocolCount++
		if err := o.DNS.Validate(); err != nil {
			return err
		}
	}
	if o.UDP != nil {
		protocolCount++
		if err := o.UDP.Validate(); err != nil {
			return err
		}
	}
	if o.Stream != nil {
		protocolCount++
		if err := o.Stream.Validate(); err != nil {
			return err
		}
	}
	if o.ICMP != nil {
		protocolCount++
		if err := o.ICMP.Validate(); err != nil {
			return err
		}
	}
	if protocolCount == 0 {
		return &ValidationError{Field: "protocol", Message: "at least one protocol observation required"}
	}
	if protocolCount > 1 {
		return &ValidationError{Field: "protocol", Message: "only one protocol observation allowed per observation"}
	}
	return nil
}

// ValidationError — ошибка валидации наблюдения
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

// TCPObservation — наблюдение за TCP-соединением
type TCPObservation struct {
	Destination string  `json:"destination"` // IP:port
	Attempt     int     `json:"attempt,omitempty"`
	Success     bool    `json:"success"`
	ConnectMs   float64 `json:"connect_ms"`
	SYNACKMs    float64 `json:"synack_ms"`
	LastByteMs  float64 `json:"last_byte_ms"`
	Error       string  `json:"error,omitempty"` // Deprecated; use the structured error fields below.
	ErrorType   string  `json:"error_type,omitempty"`
	ErrorCode   string  `json:"error_code,omitempty"`
	ErrorStage  string  `json:"error_stage,omitempty"`
	ErrorDetail string  `json:"error_detail,omitempty"`
}

func (t *TCPObservation) Validate() error {
	if t.Destination == "" {
		return &ValidationError{Field: "destination", Message: "required"}
	}
	if t.Attempt < 0 || t.Attempt > 3 {
		return &ValidationError{Field: "attempt", Message: "must be 1..3 when present"}
	}
	return nil
}

// TLObservation — наблюдение за TLS-рукопожатием
type TLObservation struct {
	Profile        string            `json:"profile,omitempty"`
	Success        bool              `json:"success,omitempty"`
	Outcome        string            `json:"outcome,omitempty"`
	Attempts       int               `json:"attempts,omitempty"`
	Version        string            `json:"version,omitempty"`      // TLSv1.2, TLSv1.3
	CipherSuite    string            `json:"cipher_suite,omitempty"` // TLS_AES_256_GCM_SHA384
	Protocol       string            `json:"protocol,omitempty"`     // ALPN protocol
	ServerName     string            `json:"server_name,omitempty"`
	CertChainValid bool              `json:"cert_chain_valid,omitempty"`
	CertIssuer     string            `json:"cert_issuer,omitempty"`
	CertSubject    string            `json:"cert_subject,omitempty"`
	CertValidFrom  string            `json:"cert_valid_from,omitempty"`
	CertValidTo    string            `json:"cert_valid_to,omitempty"`
	HandshakeMs    float64           `json:"handshake_ms,omitempty"`
	SNIMismatch    bool              `json:"sni_mismatch,omitempty"`
	ClientHello    []byte            `json:"client_hello,omitempty"`
	HandshakeLog   []TLSHandshakeLog `json:"handshake_log,omitempty"`
	ErrorType      string            `json:"error_type,omitempty"`
	ErrorCode      string            `json:"error_code,omitempty"`
	ErrorStage     string            `json:"error_stage,omitempty"`
	ErrorDetail    string            `json:"error_detail,omitempty"`
}

type TLSHandshakeLog struct {
	Message     string   `json:"message"` // ClientHello, ServerHello, etc.
	ServerName  string   `json:"server_name,omitempty"`
	Compression byte     `json:"compression,omitempty"`
	Extensions  []string `json:"extensions,omitempty"`
	TimingMs    float64  `json:"timing_ms,omitempty"`
}

func (t *TLObservation) Validate() error {
	if t.Outcome != "" {
		if t.Attempts < 1 {
			return &ValidationError{Field: "attempts", Message: "must be at least one when outcome is present"}
		}
		if t.Success {
			if t.Version == "" {
				return &ValidationError{Field: "version", Message: "required for successful handshake"}
			}
			if t.CipherSuite == "" {
				return &ValidationError{Field: "cipher_suite", Message: "required for successful handshake"}
			}
			if t.ErrorType != "" || t.ErrorCode != "" || t.ErrorStage != "" || t.ErrorDetail != "" {
				return &ValidationError{Field: "error", Message: "must be empty for successful handshake"}
			}
		} else if t.ErrorType == "" && t.ErrorCode == "" && t.ErrorDetail == "" {
			return &ValidationError{Field: "error", Message: "failure requires structured error details"}
		}
		return nil
	}
	// Legacy observations retain the original negotiated-field requirements.
	if t.Version == "" {
		return &ValidationError{Field: "version", Message: "required"}
	}
	if t.CipherSuite == "" {
		return &ValidationError{Field: "cipher_suite", Message: "required"}
	}
	return nil
}

// HTTPObservation — наблюдение за HTTP-запросом
type HTTPObservation struct {
	Method       string            `json:"method"` // GET, POST, etc.
	URL          string            `json:"url"`
	Status       int               `json:"status"`
	Headers      map[string]string `json:"headers"`
	BodySize     int64             `json:"body_size"`
	Redirects    []string          `json:"redirects,omitempty"`
	HandshakeMs  float64           `json:"handshake_ms"`
	TransferMs   float64           `json:"transfer_ms"`
	ContentTypes []string          `json:"content_types,omitempty"`
}

func (h *HTTPObservation) Validate() error {
	if h.Method == "" {
		return &ValidationError{Field: "method", Message: "required"}
	}
	if h.URL == "" {
		return &ValidationError{Field: "url", Message: "required"}
	}
	return nil
}

type DNSAnswer struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
	TTL   int    `json:"ttl"`
}

// DNSObservation — наблюдение за DNS-запросом
type DNSObservation struct {
	Type         string      `json:"type"` // A, AAAA, CNAME, etc.
	Name         string      `json:"name"` // domain being queried
	Answers      []DNSAnswer `json:"answers,omitempty"`
	ResponseCode string      `json:"response_code"`       // NOERROR, NXDOMAIN, etc.
	Resolver     string      `json:"resolver"`            // DNS server IP
	Transport    string      `json:"transport,omitempty"` // udp or tcp
	TimingMs     int64       `json:"timing_ms"`
	Question     []byte      `json:"question,omitempty"`
	AnswerData   []byte      `json:"answer_data,omitempty"`
	Error        string      `json:"error,omitempty"` // Deprecated; use the structured error fields below.
	ErrorType    string      `json:"error_type,omitempty"`
	ErrorCode    string      `json:"error_code,omitempty"`
	ErrorStage   string      `json:"error_stage,omitempty"`
	ErrorDetail  string      `json:"error_detail,omitempty"`
}

func (d *DNSObservation) Validate() error {
	if d.Type == "" {
		return &ValidationError{Field: "type", Message: "required"}
	}
	if d.Name == "" {
		return &ValidationError{Field: "name", Message: "required"}
	}
	if d.Resolver == "" {
		return &ValidationError{Field: "resolver", Message: "required"}
	}
	for _, a := range d.Answers {
		if a.Name == "" || a.Value == "" || a.TTL < 0 {
			return &ValidationError{Field: "answers", Message: "each answer requires name, value and non-negative TTL"}
		}
	}
	return nil
}

// UDPObservation — наблюдение за UDP-трафиком
type UDPObservation struct {
	Destination            string `json:"destination"` // IP:port
	PayloadSize            int    `json:"payload_size"`
	Response               []byte `json:"response,omitempty"`
	Retransmits            int    `json:"retransmits"`
	TimingMs               int64  `json:"timing_ms"`
	Timeout                bool   `json:"timeout,omitempty"`
	DestinationUnreachable bool   `json:"destination_unreachable,omitempty"`
}

func (u *UDPObservation) Validate() error {
	if u.Destination == "" {
		return &ValidationError{Field: "destination", Message: "required"}
	}
	return nil
}

// StreamObservation — наблюдение за потоковой передачей (speed test)
type StreamObservation struct {
	URL            string  `json:"url"`
	ControlURL     string  `json:"control_url,omitempty"`
	DownloadKiBps  float64 `json:"download_kibps"`
	ControlKiBps   float64 `json:"control_kibps"`
	Throttled      bool    `json:"throttled"`
	BytesDown      int64   `json:"bytes_down"`
	Reset          bool    `json:"reset"`
	Retransmission float64 `json:"retransmission"` // percentage
	DurationMs     int64   `json:"duration_ms"`
	Protocol       string  `json:"protocol,omitempty"` // HTTP, QUIC, etc.
}

func (s *StreamObservation) Validate() error {
	if s.URL == "" {
		return &ValidationError{Field: "url", Message: "required"}
	}
	return nil
}

// ICMPObservation — наблюдение за ICMP (ping)
type ICMPObservation struct {
	Destination     string  `json:"destination"`
	TTL             int     `json:"ttl"`
	Sequence        int     `json:"sequence"`
	Bytes           int     `json:"bytes"`
	ResponseMs      float64 `json:"response_ms"`
	Timeout         bool    `json:"timeout,omitempty"`
	HostUnreachable bool    `json:"host_unreachable,omitempty"`
}

func (i *ICMPObservation) Validate() error {
	if i.Destination == "" {
		return &ValidationError{Field: "destination", Message: "required"}
	}
	return nil
}

// ============== Результаты проверки ==============

// ProbeResult — результат проверки одного IP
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

	DPI      DPIAnalysis      `json:"dpi_analysis,omitempty"`
	Throttle ThrottleAnalysis `json:"throttle_analysis,omitempty"`

	ReverseDNS         string        `json:"reverse_dns,omitempty"`
	Country            string        `json:"country,omitempty"`
	ASN                uint          `json:"asn,omitempty"`
	ASNOrg             string        `json:"asn_org,omitempty"`
	WhoisNetName       string        `json:"whois_net_name,omitempty"`
	WhoisOrg           string        `json:"whois_org,omitempty"`
	IsRKNInfra         bool          `json:"is_rkn_infra,omitempty"`
	ObservedAt         *time.Time    `json:"observed_at,omitempty"`
	MethodologyVersion string        `json:"methodology_version,omitempty"`
	HTTPStatus         int           `json:"http_status,omitempty"`
	HTTPBlockPage      bool          `json:"http_block_page,omitempty"`
	Verdict            string        `json:"verdict,omitempty"`
	Observations       []Observation `json:"observations,omitempty"`
}

func (p ProbeResult) Validate() error {
	if p.IP == "" {
		return &ValidationError{Field: "ip", Message: "required"}
	}
	if p.Port < 0 || p.Port > 65535 {
		return &ValidationError{Field: "port", Message: "must be 0-65535"}
	}
	attempts := make(map[int]bool, 3)
	legacyTCP := false
	maxAttempt := 0
	for _, obs := range p.Observations {
		if err := obs.Validate(); err != nil {
			return err
		}
		if obs.TCP == nil {
			continue
		}
		if obs.TCP.Attempt == 0 {
			legacyTCP = true
			continue
		}
		if legacyTCP || attempts[obs.TCP.Attempt] {
			return &ValidationError{Field: "observations.tcp.attempt", Message: "attempts must be unique and consistently numbered"}
		}
		attempts[obs.TCP.Attempt] = obs.TCP.Success
		if obs.TCP.Attempt > maxAttempt {
			maxAttempt = obs.TCP.Attempt
		}
	}
	if legacyTCP && maxAttempt > 0 {
		return &ValidationError{Field: "observations.tcp.attempt", Message: "legacy and numbered attempts cannot be mixed"}
	}
	if maxAttempt > 3 {
		return &ValidationError{Field: "observations.tcp.attempt", Message: "maximum of three attempts exceeded"}
	}
	for attempt := 1; attempt <= maxAttempt; attempt++ {
		if _, ok := attempts[attempt]; !ok {
			return &ValidationError{Field: "observations.tcp.attempt", Message: "attempt sequence must start at one and be contiguous"}
		}
	}
	if maxAttempt > 0 && attempts[maxAttempt] != p.IsAlive {
		return &ValidationError{Field: "is_alive", Message: "must match the final TCP attempt"}
	}
	return nil
}

// ============== Отчёты ==============

// ReportMetadata — метаданные отчёта
type ReportMetadata struct {
	Timestamp  string            `json:"timestamp"`
	Targets    int               `json:"targets"`
	Ports      []int             `json:"ports"`
	Config     map[string]string `json:"config"`
	DurationMs int64             `json:"duration_ms"`
	Anomalies  int               `json:"anomalies_count"`
}

// Report — полный отчёт о проверке
type Report struct {
	Metadata  ReportMetadata `json:"metadata"`
	Results   []ProbeResult  `json:"results"`
	SpeedTest *SpeedTest     `json:"speed_test,omitempty"`
	Path      string         `json:"-"`
}

// ============== Источник проверки ==============

// SourceInfo — информация об устройстве, с которого проводится проверка
type SourceInfo struct {
	AgentID       string    `json:"agent_id,omitempty"`
	IP            string    `json:"ip"`
	City          string    `json:"city"`
	Region        string    `json:"region"`
	Country       string    `json:"country"`
	Org           string    `json:"org"`
	ASN           uint64    `json:"asn,omitempty"`
	ASNOrg        string    `json:"asn_org,omitempty"`
	ProviderLabel string    `json:"provider_label,omitempty"`
	ObservedAt    time.Time `json:"observed_at,omitempty"`
	Timezone      string    `json:"timezone"`
}

// ============== Клиент-серверная архитектура ==============

// Task — задание для агента
type Task struct {
	TaskID        string   `json:"task_id"`
	IPs           []string `json:"ips"`
	Ports         []int    `json:"ports"`
	Domain        string   `json:"domain"`
	CheckDPI      bool     `json:"check_dpi"`
	CheckThrottle bool     `json:"check_throttle"`
}

// SpeedTest compares a download from a target with a control download.
type SpeedTest struct {
	URL         string  `json:"url"`
	ControlURL  string  `json:"control_url"`
	TargetKbps  float64 `json:"target_kbps"`
	ControlKbps float64 `json:"control_kbps"`
	Throttled   bool    `json:"throttled"`
	Error       string  `json:"error,omitempty"`
}

// ReportPayload — то, что агент отправляет на сервер
type ReportPayload struct {
	JobID                   string    `json:"job_id,omitempty"`
	JobAttempt              int       `json:"job_attempt,omitempty"`
	AgentID                 string    `json:"agent_id"`
	Timestamp               time.Time `json:"timestamp"`
	SourceIP                string    `json:"source_ip"`
	SourceOrg               string    `json:"source_org"`
	SourceCity              string    `json:"source_city,omitempty"`
	SourceCountry           string    `json:"source_country,omitempty"`
	SourceASN               uint64    `json:"source_asn,omitempty"`
	SourceASNOrg            string    `json:"source_asn_org,omitempty"`
	SourceProviderLabel     string    `json:"source_provider_label,omitempty"`
	SourceNetworkObservedAt time.Time `json:"source_network_observed_at,omitempty"`
	TaskID                  string    `json:"task_id"`
	DurationMs              int64     `json:"duration_ms"`
	TargetsCount            int       `json:"targets_count,omitempty"`
	Ports                   []int     `json:"ports,omitempty"`
	// RunConfig is the effective scanner configuration of this run (see
	// docs/OBSERVATIONS.md). Servers that predate it ignore the field.
	RunConfig map[string]string `json:"run_config,omitempty"`
	Results   []ProbeResult     `json:"results"`
	SpeedTest *SpeedTest        `json:"speed_test,omitempty"`
}
