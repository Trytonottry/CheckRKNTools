package models

import (
	"fmt"
	"math"
	"net"
	"strings"
	"time"
)

// AgentMetadata is the non-secret information announced by an agent.
type AgentMetadata struct {
	Name    string `json:"name,omitempty"`
	Host    string `json:"hostname"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Version string `json:"version"`
	// Capabilities lists the probe kinds this agent can execute. Agents that
	// predate the field send none; the server treats that as tcp_tls only.
	Capabilities []string `json:"capabilities,omitempty"`
}

// NetworkObservation is a point-in-time view of the network used by an agent.
type NetworkObservation struct {
	PublicIPv4    string    `json:"public_ipv4,omitempty"`
	PublicIPv6    string    `json:"public_ipv6,omitempty"`
	ASN           uint64    `json:"asn,omitempty"`
	ASNOrg        string    `json:"asn_org,omitempty"`
	ProviderLabel string    `json:"provider_label,omitempty"`
	Source        string    `json:"source,omitempty"`
	ObservedAt    time.Time `json:"observed_at,omitempty"`
}

// ControlObservation records independent DNS, TCP and TLS outcomes for one
// resolved address of a configured control endpoint.
type ControlObservation struct {
	Endpoint       string    `json:"endpoint"`
	Hostname       string    `json:"hostname"`
	Address        string    `json:"address,omitempty"`
	AddressFamily  string    `json:"address_family"`
	Resolver       string    `json:"resolver"`
	ObservedAt     time.Time `json:"observed_at"`
	DNSSuccess     bool      `json:"dns_success"`
	DNSDurationMs  float64   `json:"dns_duration_ms"`
	DNSErrorType   string    `json:"dns_error_type,omitempty"`
	DNSErrorCode   string    `json:"dns_error_code,omitempty"`
	DNSErrorDetail string    `json:"dns_error_detail,omitempty"`
	TCPSuccess     bool      `json:"tcp_success"`
	TCPConnectMs   float64   `json:"tcp_connect_ms"`
	TCPErrorType   string    `json:"tcp_error_type,omitempty"`
	TCPErrorCode   string    `json:"tcp_error_code,omitempty"`
	TCPErrorDetail string    `json:"tcp_error_detail,omitempty"`
	TLSSuccess     bool      `json:"tls_success"`
	TLSHandshakeMs float64   `json:"tls_handshake_ms"`
	TLSVersion     string    `json:"tls_version,omitempty"`
	TLSCipherSuite string    `json:"tls_cipher_suite,omitempty"`
	TLSALPN        string    `json:"tls_alpn,omitempty"`
	TLSErrorType   string    `json:"tls_error_type,omitempty"`
	TLSErrorCode   string    `json:"tls_error_code,omitempty"`
	TLSErrorStage  string    `json:"tls_error_stage,omitempty"`
	TLSErrorDetail string    `json:"tls_error_detail,omitempty"`
}

// ControlCheckReport summarizes a bounded set of control endpoint measurements.
type ControlCheckReport struct {
	ObservedAt          time.Time            `json:"observed_at"`
	Status              string               `json:"status"`
	ConfiguredEndpoints int                  `json:"configured_endpoints"`
	HealthyEndpoints    int                  `json:"healthy_endpoints"`
	Observations        []ControlObservation `json:"observations"`
}

func (c *ControlCheckReport) Validate() error {
	if c == nil {
		return nil
	}
	if c.ObservedAt.IsZero() {
		return fmt.Errorf("control check observed_at is required")
	}
	if c.ConfiguredEndpoints < 1 || c.ConfiguredEndpoints > 5 {
		return fmt.Errorf("control check configured_endpoints must be between 1 and 5")
	}
	if c.HealthyEndpoints < 0 || c.HealthyEndpoints > c.ConfiguredEndpoints {
		return fmt.Errorf("control check healthy_endpoints is out of range")
	}
	if len(c.Observations) < c.ConfiguredEndpoints || len(c.Observations) > c.ConfiguredEndpoints*2 {
		return fmt.Errorf("control check observations count is out of range")
	}
	switch c.Status {
	case "healthy":
		if c.HealthyEndpoints != c.ConfiguredEndpoints {
			return fmt.Errorf("healthy control check requires all endpoints healthy")
		}
	case "degraded":
		if c.HealthyEndpoints < 1 || c.HealthyEndpoints >= c.ConfiguredEndpoints {
			return fmt.Errorf("degraded control check requires partial endpoint availability")
		}
	case "unavailable":
		if c.HealthyEndpoints != 0 {
			return fmt.Errorf("unavailable control check cannot have healthy endpoints")
		}
	default:
		return fmt.Errorf("unknown control check status %q", c.Status)
	}
	endpointHealth := make(map[string]bool, c.ConfiguredEndpoints)
	endpointFamilies := make(map[string]map[string]bool, c.ConfiguredEndpoints)
	for i, o := range c.Observations {
		if strings.TrimSpace(o.Endpoint) == "" || len(o.Endpoint) > 253 ||
			strings.TrimSpace(o.Hostname) == "" || len(o.Hostname) > 253 ||
			!strings.EqualFold(o.Endpoint, o.Hostname) ||
			o.Resolver == "" || len(o.Resolver) > 80 || o.ObservedAt.IsZero() {
			return fmt.Errorf("control observation %d has incomplete identity metadata", i)
		}
		if endpointFamilies[o.Endpoint] == nil {
			endpointFamilies[o.Endpoint] = make(map[string]bool, 2)
		}
		if endpointFamilies[o.Endpoint][o.AddressFamily] {
			return fmt.Errorf("control observation %d duplicates endpoint address family", i)
		}
		endpointFamilies[o.Endpoint][o.AddressFamily] = true
		endpointHealth[o.Endpoint] = endpointHealth[o.Endpoint] || o.TLSSuccess
		if o.Address != "" {
			ip := net.ParseIP(o.Address)
			if ip == nil || (o.AddressFamily != "ipv4" && o.AddressFamily != "ipv6") ||
				(o.AddressFamily == "ipv4" && ip.To4() == nil) ||
				(o.AddressFamily == "ipv6" && ip.To4() != nil) {
				return fmt.Errorf("control observation %d has invalid address or family", i)
			}
		} else if o.AddressFamily != "unknown" {
			return fmt.Errorf("control observation %d without address must use unknown family", i)
		}
		for _, duration := range []float64{o.DNSDurationMs, o.TCPConnectMs, o.TLSHandshakeMs} {
			if math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0 || duration > 60000 {
				return fmt.Errorf("control observation %d has invalid duration", i)
			}
		}
		if o.TCPSuccess && o.Address == "" {
			return fmt.Errorf("control observation %d reports TCP success without an address", i)
		}
		if o.TLSSuccess && (!o.TCPSuccess || o.TLSVersion == "" || o.TLSCipherSuite == "") {
			return fmt.Errorf("control observation %d has incomplete successful TLS metadata", i)
		}
		if !o.DNSSuccess && (o.DNSErrorType == "" || o.DNSErrorCode == "" || o.DNSErrorDetail == "") {
			return fmt.Errorf("control observation %d has incomplete DNS failure metadata", i)
		}
		if !o.TCPSuccess && o.Address != "" && (o.TCPErrorType == "" || o.TCPErrorCode == "" || o.TCPErrorDetail == "") {
			return fmt.Errorf("control observation %d has incomplete TCP failure metadata", i)
		}
		if !o.TLSSuccess && o.TCPSuccess && (o.TLSErrorType == "" || o.TLSErrorCode == "" || o.TLSErrorStage == "" || o.TLSErrorDetail == "") {
			return fmt.Errorf("control observation %d has incomplete TLS failure metadata", i)
		}
	}
	if len(endpointHealth) != c.ConfiguredEndpoints {
		return fmt.Errorf("control check contains %d unique endpoints, want %d", len(endpointHealth), c.ConfiguredEndpoints)
	}
	actualHealthy := 0
	for _, healthy := range endpointHealth {
		if healthy {
			actualHealthy++
		}
	}
	if actualHealthy != c.HealthyEndpoints {
		return fmt.Errorf("control check healthy endpoint count is %d, observations show %d", c.HealthyEndpoints, actualHealthy)
	}
	return nil
}

// AgentHeartbeat reports liveness and, periodically, network and control observations.
type AgentHeartbeat struct {
	Metadata     AgentMetadata       `json:"metadata"`
	Network      *NetworkObservation `json:"network,omitempty"`
	ControlCheck *ControlCheckReport `json:"control_check,omitempty"`
}

// AgentEnrollmentRequest redeems a one-time enrollment token.
type AgentEnrollmentRequest struct {
	EnrollmentToken string        `json:"enrollment_token"`
	RequestID       string        `json:"request_id"`
	AgentToken      string        `json:"agent_token"`
	Metadata        AgentMetadata `json:"metadata"`
}

// AgentEnrollmentResponse confirms enrollment. The client creates and stores
// its own permanent token before sending the request, making retries idempotent.
type AgentEnrollmentResponse struct {
	AgentID   string    `json:"agent_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// AgentHeartbeatResponse confirms persistence of the heartbeat.
type AgentHeartbeatResponse struct {
	OK         bool      `json:"ok"`
	ServerTime time.Time `json:"server_time"`
}
