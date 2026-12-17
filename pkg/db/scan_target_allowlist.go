package db

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"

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
func (s *TSDBStore) CheckScanJobAllowed(ctx context.Context, spec models.ScanJobSpec) error {
	rules, err := s.ActiveAllowlistRules(ctx)
	if err != nil {
		return fmt.Errorf("load allowlist: %w", err)
	}
	return checkSpecAgainstRules(spec, rules)
}

// checkSpecAgainstRules is the pure matching core, separated for tests.
func checkSpecAgainstRules(spec models.ScanJobSpec, rules []allowlist.Rule) error {
	for _, raw := range spec.Targets {
		// Targets are IP literals (optionally "IP PORT"); extract the IP.
		ipText := strings.Fields(raw)[0]
		if ip := net.ParseIP(ipText); ip != nil {
			if r := allowlist.CheckIP(ip.String(), rules); !r.Allowed {
				return fmt.Errorf("%w: target %s (%s)", ErrScanTargetDenied, ip.String(), r.Reason)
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
