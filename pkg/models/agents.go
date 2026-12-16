package models

import "time"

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

// AgentHeartbeat reports liveness and, periodically, a network observation.
type AgentHeartbeat struct {
	Metadata AgentMetadata       `json:"metadata"`
	Network  *NetworkObservation `json:"network,omitempty"`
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
