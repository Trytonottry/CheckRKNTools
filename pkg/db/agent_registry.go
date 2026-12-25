package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"ip_checker/pkg/models"
)

var (
	ErrInvalidEnrollmentToken    = errors.New("enrollment token is invalid, expired, or already used")
	ErrInvalidEnrollmentInput    = errors.New("invalid enrollment request")
	ErrInvalidNetworkObservation = errors.New("invalid network observation")
	ErrInvalidControlObservation = errors.New("invalid control observation")
	ErrAgentNotFound             = errors.New("agent not found or revoked")
	ErrInvalidAgentName          = errors.New("agent name must be 1-64 characters: letters, digits, dot, underscore or hyphen")
	ErrAgentNameAlreadyUsed      = errors.New("agent name already exists; use a new name to preserve agent history")
	ErrEnrollmentPending         = errors.New("an unexpired enrollment token already exists for this agent name")
	ErrAgentLimitReached         = errors.New("agent limit reached for this Telegram account")
)

var agentNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var agentRequestIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-5][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

type EnrollmentToken struct {
	ID        string
	Name      string
	Token     string
	ExpiresAt time.Time
}

type AgentRecord struct {
	ID                string
	Name              string
	Status            string
	Hostname          string
	OS                string
	Arch              string
	Version           string
	CreatedAt         time.Time
	LastSeenAt        *time.Time
	CurrentPublicIPv4 string
	CurrentPublicIPv6 string
	CurrentASN        *int64
	CurrentASNOrg     string
	CurrentProvider   string
}

type AgentCredential struct {
	AgentID string
	Name    string
}

func (s *TSDBStore) CreateEnrollmentToken(ctx context.Context, name, createdBy string, ttl time.Duration) (*EnrollmentToken, error) {
	return s.createEnrollmentToken(ctx, name, createdBy, ttl, nil)
}

func (s *TSDBStore) CreateEnrollmentTokenForOwner(ctx context.Context, name string, ownerTelegramID int64, ttl time.Duration) (*EnrollmentToken, error) {
	if ownerTelegramID <= 0 {
		return nil, ErrInvalidEnrollmentInput
	}
	createdBy := fmt.Sprintf("telegram:%d", ownerTelegramID)
	return s.createEnrollmentToken(ctx, name, createdBy, ttl, &ownerTelegramID)
}

func (s *TSDBStore) createEnrollmentToken(ctx context.Context, name, createdBy string, ttl time.Duration, ownerTelegramID *int64) (*EnrollmentToken, error) {
	name = strings.TrimSpace(name)
	if !agentNamePattern.MatchString(name) {
		return nil, ErrInvalidAgentName
	}
	if ttl < 5*time.Minute || ttl > 72*time.Hour {
		return nil, fmt.Errorf("enrollment TTL must be between 5m and 72h")
	}
	if createdBy == "" {
		createdBy = "local-admin"
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin enrollment token creation: %w", err)
	}
	defer tx.Rollback(ctx)

	if ownerTelegramID != nil {
		// Serialize token creation per Telegram account so concurrent requests
		// cannot bypass the active-agent + pending-enrollment limit.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, *ownerTelegramID); err != nil {
			return nil, fmt.Errorf("lock Telegram account enrollment: %w", err)
		}
		var ownedCount int
		if err := tx.QueryRow(ctx, `
			SELECT
				(SELECT COUNT(*) FROM agents WHERE owner_telegram_id = $1 AND status = 'active') +
				(SELECT COUNT(*) FROM agent_enrollment_tokens
				 WHERE owner_telegram_id = $1 AND used_at IS NULL AND expires_at > NOW())
		`, *ownerTelegramID).Scan(&ownedCount); err != nil {
			return nil, fmt.Errorf("count owned agents: %w", err)
		}
		if ownedCount >= 3 {
			return nil, ErrAgentLimitReached
		}
	}

	var nameExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agents WHERE name = $1)`, name).Scan(&nameExists); err != nil {
		return nil, fmt.Errorf("check agent name: %w", err)
	}
	if nameExists {
		return nil, ErrAgentNameAlreadyUsed
	}
	var pendingExists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_enrollment_tokens
			WHERE agent_name = $1 AND used_at IS NULL AND expires_at > NOW()
		)
	`, name).Scan(&pendingExists); err != nil {
		return nil, fmt.Errorf("check pending enrollment: %w", err)
	}
	if pendingExists {
		return nil, ErrEnrollmentPending
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM agent_enrollment_tokens WHERE used_at IS NULL AND expires_at <= NOW()
	`); err != nil {
		return nil, fmt.Errorf("cleanup expired enrollment tokens: %w", err)
	}

	id, err := newUUID()
	if err != nil {
		return nil, err
	}
	rawToken, err := newSecret("enr")
	if err != nil {
		return nil, err
	}
	hash := hashSecret(rawToken)
	expiresAt := time.Now().UTC().Add(ttl)

	_, err = tx.Exec(ctx, `
		INSERT INTO agent_enrollment_tokens
			(id, agent_name, token_hash, expires_at, created_by, owner_telegram_id)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, id, name, hash[:], expiresAt, createdBy, ownerTelegramID)
	if err != nil {
		return nil, fmt.Errorf("insert enrollment token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit enrollment token: %w", err)
	}

	return &EnrollmentToken{ID: id, Name: name, Token: rawToken, ExpiresAt: expiresAt}, nil
}

func (s *TSDBStore) RedeemEnrollmentToken(ctx context.Context, rawToken, requestID, agentToken string, metadata models.AgentMetadata) (*AgentCredential, error) {
	if len(rawToken) < 20 || len(rawToken) > 256 || !validAgentToken(agentToken) {
		return nil, ErrInvalidEnrollmentToken
	}
	if !agentRequestIDPattern.MatchString(requestID) {
		return nil, ErrInvalidEnrollmentInput
	}
	metadata.Host = bounded(metadata.Host, 255)
	metadata.OS = bounded(metadata.OS, 80)
	metadata.Arch = bounded(metadata.Arch, 40)
	metadata.Version = bounded(metadata.Version, 80)

	tokenHash := hashSecret(rawToken)
	agentHash := hashSecret(agentToken)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin enrollment: %w", err)
	}
	defer tx.Rollback(ctx)

	var agentName string
	var expiresAt time.Time
	var usedAt *time.Time
	var usedInstanceID, usedAgentID *string
	var ownerTelegramID pgtype.Int8
	err = tx.QueryRow(ctx, `
		SELECT agent_name, expires_at, used_at, used_instance_id::text, used_agent_id::text, owner_telegram_id
		FROM agent_enrollment_tokens
		WHERE token_hash = $1
		FOR UPDATE
	`, tokenHash[:]).Scan(&agentName, &expiresAt, &usedAt, &usedInstanceID, &usedAgentID, &ownerTelegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidEnrollmentToken
	}
	if err != nil {
		return nil, fmt.Errorf("lookup enrollment token: %w", err)
	}

	// A retry from the same installation returns the same agent identity.
	// The client created and persisted agentToken before its first request, so
	// a lost HTTP response cannot strand a consumed one-time enrollment token.
	if usedAt != nil {
		if usedInstanceID == nil || usedAgentID == nil || *usedInstanceID != requestID {
			return nil, ErrInvalidEnrollmentToken
		}
		var storedHash []byte
		var status string
		err := tx.QueryRow(ctx, `
			SELECT token_hash, status FROM agents WHERE id = $1 FOR UPDATE
		`, *usedAgentID).Scan(&storedHash, &status)
		if err != nil || status != "active" || subtle.ConstantTimeCompare(storedHash, agentHash[:]) != 1 {
			return nil, ErrInvalidEnrollmentToken
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit enrollment retry: %w", err)
		}
		return &AgentCredential{AgentID: *usedAgentID, Name: agentName}, nil
	}
	if !expiresAt.After(time.Now()) {
		return nil, ErrInvalidEnrollmentToken
	}

	agentID, err := newUUID()
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO agents
			(id, name, token_hash, hostname, operating_system, architecture, agent_version, capabilities, owner_telegram_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)
	`, agentID, agentName, agentHash[:], metadata.Host, metadata.OS, metadata.Arch, metadata.Version, cleanAgentCapabilities(metadata.Capabilities), nullableInt8(ownerTelegramID))
	if err != nil {
		return nil, fmt.Errorf("create agent: %w", err)
	}

	_, err = tx.Exec(ctx, `
		UPDATE agent_enrollment_tokens
		SET used_at = NOW(), used_instance_id = $2, used_agent_id = $3
		WHERE token_hash = $1
	`, tokenHash[:], requestID, agentID)
	if err != nil {
		return nil, fmt.Errorf("consume enrollment token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit enrollment: %w", err)
	}
	return &AgentCredential{AgentID: agentID, Name: agentName}, nil
}

func (s *TSDBStore) AuthenticateAgentToken(ctx context.Context, rawToken string) (*AgentRecord, error) {
	if len(rawToken) < 20 || len(rawToken) > 256 {
		return nil, ErrAgentNotFound
	}
	hash := hashSecret(rawToken)
	var agent AgentRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, name, status, hostname, operating_system, architecture,
		       agent_version, created_at, last_seen_at,
		       COALESCE(current_public_ipv4::text, ''),
		       COALESCE(current_public_ipv6::text, ''),
	       current_asn, current_asn_org, current_provider_label
		FROM agents
		WHERE token_hash = $1 AND status = 'active'
	`, hash[:]).Scan(
		&agent.ID, &agent.Name, &agent.Status, &agent.Hostname, &agent.OS,
		&agent.Arch, &agent.Version, &agent.CreatedAt, &agent.LastSeenAt,
		&agent.CurrentPublicIPv4, &agent.CurrentPublicIPv6, &agent.CurrentASN,
		&agent.CurrentASNOrg, &agent.CurrentProvider,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("authenticate agent: %w", err)
	}
	return &agent, nil
}

// cleanAgentCapabilities normalizes advertised probe kinds: unknown kinds are
// dropped, duplicates removed, and the result marshaled for JSONB storage. It
// returns nil when nothing usable was advertised so callers keep the stored
// value instead of overwriting it with an empty list.
func cleanAgentCapabilities(kinds []string) any {
	if len(kinds) == 0 {
		return nil
	}
	cleaned := make([]string, 0, len(kinds))
	seen := make(map[string]struct{}, len(kinds))
	for _, kind := range kinds {
		kind = strings.ToLower(strings.TrimSpace(kind))
		if !models.IsKnownProbeKind(kind) {
			continue
		}
		if _, dup := seen[kind]; dup {
			continue
		}
		seen[kind] = struct{}{}
		cleaned = append(cleaned, kind)
	}
	if len(cleaned) == 0 {
		return nil
	}
	if data, err := json.Marshal(cleaned); err == nil {
		return string(data)
	}
	return nil
}

func (s *TSDBStore) RecordAgentHeartbeat(ctx context.Context, agentID string, heartbeat models.AgentHeartbeat) error {
	meta := heartbeat.Metadata
	if heartbeat.Network != nil {
		if err := validatePublicIP(heartbeat.Network.PublicIPv4, true); err != nil {
			return fmt.Errorf("%w: public_ipv4: %v", ErrInvalidNetworkObservation, err)
		}
		if err := validatePublicIP(heartbeat.Network.PublicIPv6, false); err != nil {
			return fmt.Errorf("%w: public_ipv6: %v", ErrInvalidNetworkObservation, err)
		}
	}
	if err := heartbeat.ControlCheck.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidControlObservation, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin heartbeat: %w", err)
	}
	defer tx.Rollback(ctx)

	var ipv4, ipv6, asn any
	var asnOrg, provider string
	if heartbeat.Network != nil {
		if heartbeat.Network.PublicIPv4 != "" {
			ipv4 = heartbeat.Network.PublicIPv4
		}
		if heartbeat.Network.PublicIPv6 != "" {
			ipv6 = heartbeat.Network.PublicIPv6
		}
		if heartbeat.Network.ASN > 0 {
			asn = int64(heartbeat.Network.ASN)
		}
		asnOrg = bounded(heartbeat.Network.ASNOrg, 255)
		provider = bounded(heartbeat.Network.ProviderLabel, 255)
	}

	capabilities := cleanAgentCapabilities(meta.Capabilities)
	result, err := tx.Exec(ctx, `
		UPDATE agents
		SET last_seen_at = NOW(),
		    hostname = COALESCE(NULLIF($2, ''), hostname),
		    operating_system = COALESCE(NULLIF($3, ''), operating_system),
		    architecture = COALESCE(NULLIF($4, ''), architecture),
		    agent_version = COALESCE(NULLIF($5, ''), agent_version),
		    current_public_ipv4 = CASE WHEN $6::boolean THEN $7::inet ELSE current_public_ipv4 END,
		    current_public_ipv6 = CASE WHEN $6::boolean THEN $8::inet ELSE current_public_ipv6 END,
		    current_asn = CASE WHEN $6::boolean THEN $9::bigint ELSE current_asn END,
		    current_asn_org = CASE WHEN $6::boolean THEN $10::text ELSE current_asn_org END,
		    current_provider_label = CASE WHEN $6::boolean THEN $11::text ELSE current_provider_label END,
		    capabilities = COALESCE($12::jsonb, capabilities)
		WHERE id = $1 AND status = 'active'
	`, agentID, bounded(meta.Host, 255), bounded(meta.OS, 80), bounded(meta.Arch, 40), bounded(meta.Version, 80), heartbeat.Network != nil, ipv4, ipv6, asn, asnOrg, provider, capabilities)
	if err != nil {
		return fmt.Errorf("update agent heartbeat: %w", err)
	}
	if result.RowsAffected() != 1 {
		return ErrAgentNotFound
	}

	if heartbeat.Network != nil {
		network := heartbeat.Network
		var observedASN any
		if network.ASN > 0 {
			observedASN = int64(network.ASN)
		}
		var clientObservedAt any
		if !network.ObservedAt.IsZero() {
			// Store client time separately; observed_at remains DB/server receive time.
			clientObservedAt = network.ObservedAt.UTC()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO agent_network_observations
				(agent_id, public_ipv4, public_ipv6, asn, asn_org, provider_label, discovery_source, client_observed_at)
			VALUES ($1, $2::inet, $3::inet, $4, $5, $6, $7, $8)
		`, agentID, ipv4, ipv6, observedASN, asnOrg, provider, bounded(network.Source, 80), clientObservedAt); err != nil {
			return fmt.Errorf("insert network observation: %w", err)
		}
	}

	if check := heartbeat.ControlCheck; check != nil {
		observations, err := json.Marshal(check.Observations)
		if err != nil {
			return fmt.Errorf("%w: encode observations: %v", ErrInvalidControlObservation, err)
		}
		var clientObservedAt any
		if !check.ObservedAt.IsZero() {
			clientObservedAt = check.ObservedAt.UTC()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO agent_control_checks
				(agent_id, client_observed_at, status, configured_endpoints, healthy_endpoints, observations)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb)
		`, agentID, clientObservedAt, check.Status, check.ConfiguredEndpoints, check.HealthyEndpoints, string(observations)); err != nil {
			return fmt.Errorf("insert agent control check: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit heartbeat: %w", err)
	}
	return nil
}

func (s *TSDBStore) ListAgents(ctx context.Context) ([]AgentRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, name, status, hostname, operating_system, architecture,
		       agent_version, created_at, last_seen_at,
		       COALESCE(current_public_ipv4::text, ''),
		       COALESCE(current_public_ipv6::text, ''),
		       current_asn, current_asn_org, current_provider_label
		FROM agents
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	defer rows.Close()

	var agents []AgentRecord
	for rows.Next() {
		var agent AgentRecord
		if err := rows.Scan(
			&agent.ID, &agent.Name, &agent.Status, &agent.Hostname, &agent.OS,
			&agent.Arch, &agent.Version, &agent.CreatedAt, &agent.LastSeenAt,
			&agent.CurrentPublicIPv4, &agent.CurrentPublicIPv6, &agent.CurrentASN,
			&agent.CurrentASNOrg, &agent.CurrentProvider,
		); err != nil {
			return nil, fmt.Errorf("scan agent: %w", err)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate agents: %w", err)
	}
	return agents, nil
}

func nullableInt8(value pgtype.Int8) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

// ListOwnedAgents returns only agents owned by the supplied Telegram account.
func (s *TSDBStore) ListOwnedAgents(ctx context.Context, ownerTelegramID int64) ([]AgentRecord, error) {
	if ownerTelegramID <= 0 {
		return nil, ErrInvalidEnrollmentInput
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, name, status, hostname, operating_system, architecture,
		       agent_version, created_at, last_seen_at,
		       COALESCE(current_public_ipv4::text, ''),
		       COALESCE(current_public_ipv6::text, ''),
		       current_asn, current_asn_org, current_provider_label
		FROM agents
		WHERE owner_telegram_id = $1
		ORDER BY created_at DESC
	`, ownerTelegramID)
	if err != nil {
		return nil, fmt.Errorf("list owned agents: %w", err)
	}
	defer rows.Close()

	var agents []AgentRecord
	for rows.Next() {
		var agent AgentRecord
		if err := rows.Scan(
			&agent.ID, &agent.Name, &agent.Status, &agent.Hostname, &agent.OS,
			&agent.Arch, &agent.Version, &agent.CreatedAt, &agent.LastSeenAt,
			&agent.CurrentPublicIPv4, &agent.CurrentPublicIPv6, &agent.CurrentASN,
			&agent.CurrentASNOrg, &agent.CurrentProvider,
		); err != nil {
			return nil, fmt.Errorf("scan owned agent: %w", err)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate owned agents: %w", err)
	}
	return agents, nil
}

// RevokeOwnedAgent prevents one Telegram account from revoking another account's agent.
func (s *TSDBStore) RevokeOwnedAgent(ctx context.Context, ownerTelegramID int64, agentID string) error {
	if ownerTelegramID <= 0 || !agentRequestIDPattern.MatchString(agentID) {
		return ErrAgentNotFound
	}
	result, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET status = 'revoked', revoked_at = NOW()
		WHERE id = $1 AND owner_telegram_id = $2 AND status = 'active'
	`, agentID, ownerTelegramID)
	if err != nil {
		return fmt.Errorf("revoke owned agent: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrAgentNotFound
	}
	return nil
}

func (s *TSDBStore) RevokeAgent(ctx context.Context, agentID string) error {
	result, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET status = 'revoked', revoked_at = NOW()
		WHERE id = $1 AND status = 'active'
	`, agentID)
	if err != nil {
		return fmt.Errorf("revoke agent: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrAgentNotFound
	}
	return nil
}

func validAgentToken(token string) bool {
	if !strings.HasPrefix(token, "agt_") {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, "agt_"))
	return err == nil && len(decoded) == 32
}

func newSecret(prefix string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	return prefix + "_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate UUID: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	hexValue := hex.EncodeToString(b[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", hexValue[:8], hexValue[8:12], hexValue[12:16], hexValue[16:20], hexValue[20:]), nil
}

func hashSecret(secret string) [32]byte {
	return sha256.Sum256([]byte(secret))
}

func bounded(value string, max int) string {
	value = strings.TrimSpace(value)
	for len(value) > max {
		_, size := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-size]
	}
	return value
}

func validatePublicIP(value string, wantIPv4 bool) error {
	if value == "" {
		return nil
	}
	ip := net.ParseIP(value)
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("must be a valid public IP address")
	}
	if wantIPv4 && ip.To4() == nil {
		return fmt.Errorf("must be IPv4")
	}
	if !wantIPv4 && ip.To4() != nil {
		return fmt.Errorf("must be IPv6")
	}
	return nil
}
