package db

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"

	"ip_checker/pkg/allowlist"
	"ip_checker/pkg/models"
)

// ErrScanTargetDenied is returned when a scan job's targets are not covered
// by the active allowlist. Default is deny.
var ErrScanTargetDenied = fmt.Errorf("scan target not permitted by allowlist")

// CheckScanJobAllowed verifies every target and hostname field of a job spec
// against the active scan-target rules. IP literals are matched against ip/cidr
// rules; hostnames (Domain, ControlDomain, SpeedURL hosts) against domain
// rules. Deny rules always win; anything unmatched is denied.
type scanTargetRuleQueryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *TSDBStore) CheckScanJobAllowed(ctx context.Context, spec models.ScanJobSpec) error {
	return checkScanJobAllowed(ctx, s.pool, spec)
}

func checkScanJobAllowed(ctx context.Context, queryer scanTargetRuleQueryer, spec models.ScanJobSpec) error {
	// Exact IP rules are queried with the same indexed set-membership pattern
	// as bulk lists. Only CIDR and domain rules are loaded into Go.
	rows, err := queryer.Query(ctx, `
		SELECT id, kind, value, action, list_name, active
		FROM scan_target_rules
		WHERE active AND kind IN ('cidr', 'domain')
	`)
	if err != nil {
		return fmt.Errorf("load CIDR/domain allowlist rules: %w", err)
	}
	rules := make([]allowlist.Rule, 0)
	for rows.Next() {
		var rule allowlist.Rule
		if err := rows.Scan(&rule.ID, &rule.Kind, &rule.Value, &rule.Action, &rule.ListName, &rule.Active); err != nil {
			rows.Close()
			return fmt.Errorf("scan allowlist rule: %w", err)
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate allowlist rules: %w", err)
	}
	rows.Close()

	ips := make([]string, 0, len(spec.Targets))
	for _, raw := range spec.Targets {
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			continue
		}
		if ip := net.ParseIP(fields[0]); ip != nil {
			ips = append(ips, ip.String())
		}
	}
	exactRules, err := activeManualExactIPRules(ctx, queryer, ips)
	if err != nil {
		return fmt.Errorf("check exact IP allowlist rules: %w", err)
	}
	bulkAllowed, err := activeBulkAllowedIPs(ctx, queryer, ips)
	if err != nil {
		return fmt.Errorf("check bulk IP allowlist: %w", err)
	}
	return checkSpecAgainstRulesBulkAndExact(spec, rules, bulkAllowed, exactRules)
}

// checkSpecAgainstRules is the pure manual-rule matching core, separated for tests.
func checkSpecAgainstRules(spec models.ScanJobSpec, rules []allowlist.Rule) error {
	return checkSpecAgainstRulesAndBulk(spec, rules, nil)
}

type exactIPRuleDecision struct {
	Allowed bool
	Denied  bool
}

// checkSpecAgainstRulesAndBulk is the pure matcher used by unit tests and
// retains the original semantics when exactRules is nil.
func checkSpecAgainstRulesAndBulk(spec models.ScanJobSpec, rules []allowlist.Rule, bulkAllowed map[string]bool) error {
	return checkSpecAgainstRulesBulkAndExact(spec, rules, bulkAllowed, nil)
}

func checkSpecAgainstRulesBulkAndExact(
	spec models.ScanJobSpec,
	rules []allowlist.Rule,
	bulkAllowed map[string]bool,
	exactRules map[string]exactIPRuleDecision,
) error {
	for _, raw := range spec.Targets {
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			return fmt.Errorf("%w: empty target", ErrScanTargetDenied)
		}
		ipText := fields[0]
		if ip := net.ParseIP(ipText); ip != nil {
			canonical := ip.String()
			cidrResult := allowlist.CheckIP(canonical, rules)
			exact := exactRules[canonical]
			// Deny always wins across exact, CIDR and bulk sources. Any
			// explicit allow (exact/CIDR/bulk) satisfies default-deny.
			if exact.Denied || strings.HasPrefix(cidrResult.Reason, "denied by ") {
				return fmt.Errorf("%w: target %s (explicit deny rule)", ErrScanTargetDenied, canonical)
			}
			if !exact.Allowed && !cidrResult.Allowed && !bulkAllowed[canonical] {
				return fmt.Errorf("%w: target %s (no matching allow rule)", ErrScanTargetDenied, canonical)
			}
			continue
		}
		// Non-IP target (shouldn't happen post-Validate, but be safe): treat as domain.
		if r := allowlist.Check(ipText, rules); !r.Allowed {
			return fmt.Errorf("%w: target %s (%s)", ErrScanTargetDenied, ipText, r.Reason)
		}
	}
	for _, host := range specHostnames(spec) {
		if r := allowlist.Check(host, rules); !r.Allowed {
			return fmt.Errorf("%w: host %s (%s)", ErrScanTargetDenied, host, r.Reason)
		}
	}
	return nil
}

// activeManualExactIPRules checks only the exact IP rules referenced by this
// job. It avoids transferring a potentially large exact-IP ruleset to Go.
func activeManualExactIPRules(
	ctx context.Context,
	queryer scanTargetRuleQueryer,
	ips []string,
) (map[string]exactIPRuleDecision, error) {
	out := make(map[string]exactIPRuleDecision)
	if len(ips) == 0 {
		return out, nil
	}
	rows, err := queryer.Query(ctx, `
		SELECT host(target.ip::inet), bool_or(rule.action = 'allow'), bool_or(rule.action = 'deny')
		FROM unnest($1::text[]) AS target(ip)
		JOIN scan_target_rules AS rule
		  ON rule.active AND rule.kind = 'ip' AND rule.value = host(target.ip::inet)
		GROUP BY target.ip
	`, ips)
	if err != nil {
		return nil, fmt.Errorf("query exact manual IP rules: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		var decision exactIPRuleDecision
		if err := rows.Scan(&ip, &decision.Allowed, &decision.Denied); err != nil {
			return nil, fmt.Errorf("scan exact manual IP rule: %w", err)
		}
		parsed := net.ParseIP(ip)
		if parsed != nil {
			out[parsed.String()] = decision
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate exact manual IP rules: %w", err)
	}
	return out, nil
}

// specHostnames extracts hostname fields that agents will connect to.
func specHostnames(spec models.ScanJobSpec) []string {
	var out []string
	if spec.EffectiveKind() == models.ProbeKindDNS {
		// The DNS query name is the measured domain. The resolver is
		// infrastructure (like the agent's own network), recorded in the spec
		// for provenance but not subject to target allowlisting — the same
		// semantics as hostname jobs, where the operator authorizes the name,
		// not every infrastructure endpoint the agent happens to use.
		if h := strings.TrimSpace(spec.DNSQueryName); h != "" {
			out = append(out, h)
		}
		return out
	}
	if h := strings.TrimSpace(spec.Domain); h != "" {
		out = append(out, h)
	}
	if h := strings.TrimSpace(spec.ControlDomain); h != "" {
		out = append(out, h)
	}
	for _, raw := range []string{spec.SpeedURL, spec.SpeedControlURL} {
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			if h, _, err := net.SplitHostPort(u.Host); err == nil {
				out = append(out, h)
			} else {
				out = append(out, u.Hostname())
			}
		}
	}
	return out
}

// FilterActiveBulkIPTargets removes individually denied targets from one
// scheduler batch. The source list version must still be active; a deactivated
// or superseded list yields no targets. Manual exact-IP and CIDR denies are
// applied per address so one deny does not discard an otherwise valid batch.
func (s *TSDBStore) FilterActiveBulkIPTargets(ctx context.Context, listID int64, targets []string) ([]string, error) {
	if listID < 1 {
		return nil, fmt.Errorf("bulk IP list ID must be positive")
	}
	if len(targets) == 0 {
		return nil, nil
	}

	normalized := make([]string, 0, len(targets))
	ips := make([]string, 0, len(targets))
	for _, raw := range targets {
		target, err := models.ParseScanTarget(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid bulk scheduler target %q: %w", raw, err)
		}
		fields := strings.Fields(target)
		if len(fields) == 0 {
			continue
		}
		ip := net.ParseIP(fields[0])
		if ip == nil {
			return nil, fmt.Errorf("bulk scheduler target %q is not an IP address", raw)
		}
		normalized = append(normalized, target)
		ips = append(ips, ip.String())
	}
	if len(ips) == 0 {
		return nil, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, kind, value, action, list_name, active
		FROM scan_target_rules
		WHERE active AND kind = 'cidr' AND action = 'deny'
	`)
	if err != nil {
		return nil, fmt.Errorf("load active CIDR deny rules: %w", err)
	}
	cidrDenies := make([]allowlist.Rule, 0)
	for rows.Next() {
		var rule allowlist.Rule
		if err := rows.Scan(&rule.ID, &rule.Kind, &rule.Value, &rule.Action, &rule.ListName, &rule.Active); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan active CIDR deny rule: %w", err)
		}
		cidrDenies = append(cidrDenies, rule)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate active CIDR deny rules: %w", err)
	}
	rows.Close()

	exactRules, err := activeManualExactIPRules(ctx, s.pool, ips)
	if err != nil {
		return nil, fmt.Errorf("load exact IP deny rules: %w", err)
	}
	membership, err := activeBulkListIPs(ctx, s.pool, listID, ips)
	if err != nil {
		return nil, fmt.Errorf("verify pinned bulk list membership: %w", err)
	}

	filtered := make([]string, 0, len(normalized))
	for i, ip := range ips {
		if !membership[ip] {
			continue
		}
		if exactRules[ip].Denied {
			continue
		}
		cidrResult := allowlist.CheckIP(ip, cidrDenies)
		if strings.HasPrefix(cidrResult.Reason, "denied by ") {
			continue
		}
		filtered = append(filtered, normalized[i])
	}
	return filtered, nil
}

func activeBulkListIPs(ctx context.Context, queryer scanTargetRuleQueryer, listID int64, ips []string) (map[string]bool, error) {
	active := make(map[string]bool)
	if len(ips) == 0 {
		return active, nil
	}
	rows, err := queryer.Query(ctx, `
		SELECT DISTINCT host(entry.ip)
		FROM unnest($1::text[]) AS target(ip)
		JOIN scan_target_ip_entries AS entry
		  ON entry.ip = target.ip::inet AND entry.list_id = $2
		JOIN scan_target_ip_lists AS list
		  ON list.id = entry.list_id AND list.status = 'active'
	`, ips, listID)
	if err != nil {
		return nil, fmt.Errorf("query pinned active bulk IP membership: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, fmt.Errorf("scan pinned active bulk IP membership: %w", err)
		}
		parsed := net.ParseIP(ip)
		if parsed != nil {
			active[parsed.String()] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pinned active bulk IP membership: %w", err)
	}
	return active, nil
}

// ActiveBulkAllowedIPs performs one indexed, set-based lookup for all exact IP
// targets in a job. It never loads the bulk list into application memory.
func (s *TSDBStore) ActiveBulkAllowedIPs(ctx context.Context, ips []string) (map[string]bool, error) {
	return activeBulkAllowedIPs(ctx, s.pool, ips)
}

func activeBulkAllowedIPs(ctx context.Context, queryer scanTargetRuleQueryer, ips []string) (map[string]bool, error) {
	allowed := make(map[string]bool)
	if len(ips) == 0 {
		return allowed, nil
	}
	rows, err := queryer.Query(ctx, `
		SELECT DISTINCT host(entry.ip)
		FROM unnest($1::text[]) AS target(ip)
		JOIN scan_target_ip_entries AS entry ON entry.ip = target.ip::inet
		JOIN scan_target_ip_lists AS list ON list.id = entry.list_id
		WHERE list.status = 'active'
	`, ips)
	if err != nil {
		return nil, fmt.Errorf("query active bulk IP membership: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, fmt.Errorf("scan active bulk IP membership: %w", err)
		}
		parsed := net.ParseIP(ip)
		if parsed != nil {
			allowed[parsed.String()] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active bulk IP membership: %w", err)
	}
	return allowed, nil
}
