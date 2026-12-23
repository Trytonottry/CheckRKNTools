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
	rows, err := queryer.Query(ctx, `
		SELECT id, kind, value, action, list_name, active
		FROM scan_target_rules WHERE active
	`)
	if err != nil {
		return fmt.Errorf("load allowlist rules: %w", err)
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
	bulkAllowed, err := activeBulkAllowedIPs(ctx, queryer, ips)
	if err != nil {
		return fmt.Errorf("check bulk IP allowlist: %w", err)
	}
	return checkSpecAgainstRulesAndBulk(spec, rules, bulkAllowed)
}

// checkSpecAgainstRules is the pure manual-rule matching core, separated for tests.
func checkSpecAgainstRules(spec models.ScanJobSpec, rules []allowlist.Rule) error {
	return checkSpecAgainstRulesAndBulk(spec, rules, nil)
}

func checkSpecAgainstRulesAndBulk(spec models.ScanJobSpec, rules []allowlist.Rule, bulkAllowed map[string]bool) error {
	for _, raw := range spec.Targets {
		// Targets are IP literals (optionally "IP PORT"); extract the IP.
		ipText := strings.Fields(raw)[0]
		if ip := net.ParseIP(ipText); ip != nil {
			if r := allowlist.CheckIP(ip.String(), rules); !r.Allowed {
				// Explicit manual deny rules retain global precedence over bulk
				// allowlist membership. A bulk match only fills default-deny.
				if strings.HasPrefix(r.Reason, "denied by ") || !bulkAllowed[ip.String()] {
					return fmt.Errorf("%w: target %s (%s)", ErrScanTargetDenied, ip.String(), r.Reason)
				}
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
		SELECT DISTINCT entry.ip::text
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
