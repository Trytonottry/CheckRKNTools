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

// ============== Результаты проверки ==============

// ProbeResult — результат проверки одного IP
type ProbeResult struct {
	IP             string  `json:"ip"`
	Port           int     `json:"port"`
	IsAlive        bool    `json:"is_alive"`
	ErrorType      string  `json:"error_type,omitempty"`
	ErrorDetail    string  `json:"error_detail,omitempty"`
	TCPHandshakeMs float64 `json:"tcp_handshake_ms"`
	TotalMs        float64 `json:"total_ms"`

	DPI      DPIAnalysis      `json:"dpi_analysis,omitempty"`
	Throttle ThrottleAnalysis `json:"throttle_analysis,omitempty"`

	ReverseDNS         string     `json:"reverse_dns,omitempty"`
	Country            string     `json:"country,omitempty"`
	ASN                uint       `json:"asn,omitempty"`
	ASNOrg             string     `json:"asn_org,omitempty"`
	WhoisNetName       string     `json:"whois_net_name,omitempty"`
	WhoisOrg           string     `json:"whois_org,omitempty"`
	IsRKNInfra         bool       `json:"is_rkn_infra,omitempty"`
	ObservedAt         *time.Time `json:"observed_at,omitempty"`
	MethodologyVersion string     `json:"methodology_version,omitempty"`
	HTTPStatus         int        `json:"http_status,omitempty"`
	HTTPBlockPage      bool       `json:"http_block_page,omitempty"`
	Verdict            string     `json:"verdict,omitempty"`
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
	JobID                   string        `json:"job_id,omitempty"`
	JobAttempt              int           `json:"job_attempt,omitempty"`
	AgentID                 string        `json:"agent_id"`
	Timestamp               time.Time     `json:"timestamp"`
	SourceIP                string        `json:"source_ip"`
	SourceOrg               string        `json:"source_org"`
	SourceCity              string        `json:"source_city,omitempty"`
	SourceCountry           string        `json:"source_country,omitempty"`
	SourceASN               uint64        `json:"source_asn,omitempty"`
	SourceASNOrg            string        `json:"source_asn_org,omitempty"`
	SourceProviderLabel     string        `json:"source_provider_label,omitempty"`
	SourceNetworkObservedAt time.Time     `json:"source_network_observed_at,omitempty"`
	TaskID                  string        `json:"task_id"`
	DurationMs              int64         `json:"duration_ms"`
	TargetsCount            int           `json:"targets_count,omitempty"`
	Ports                   []int         `json:"ports,omitempty"`
	Results                 []ProbeResult `json:"results"`
	SpeedTest               *SpeedTest    `json:"speed_test,omitempty"`
}
