// Package allowlist implements the scan-target allowlist: an explicit,
// operator-confirmed set of IPs, CIDRs and domains permitted for scanning.
// Membership in research datasets never implies permission; matching is
// default-deny and explicit deny rules always win.
package allowlist

import (
	"fmt"
	"net"
	"strings"
)

// Rule is one allowlist entry. Kind is "ip", "cidr" or "domain"; Value is the
// normalized form (canonical IP, CIDR network, lowercased domain).
type Rule struct {
	ID          int64
	Kind        string
	Value       string
	Action      string // "allow" or "deny"
	ListName    string
	Note        string
	Provenance  string
	ConfirmedBy string
	Active      bool
}

// NormalizeRule validates and canonicalizes a rule value. It rejects values
// that cannot be represented safely (including alternative IP spellings —
// net.ParseIP + String() canonicalization defeats IPv4-mapped-IPv6 tricks).
func NormalizeRule(kind, value string) (string, error) {
	value = strings.TrimSpace(value)
	switch kind {
	case "ip":
		ip := net.ParseIP(value)
		if ip == nil {
			return "", fmt.Errorf("invalid IP %q", value)
		}
		return ip.String(), nil
	case "cidr":
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return "", fmt.Errorf("invalid CIDR %q: %w", value, err)
		}
		return network.String(), nil
	case "domain":
		d := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(value), "."))
		if d == "" || strings.ContainsAny(d, "/\\ \t\r\n@:") || len(d) > 253 {
			return "", fmt.Errorf("invalid domain %q", value)
		}
		for _, label := range strings.Split(d, ".") {
			if label == "" || len(label) > 63 {
				return "", fmt.Errorf("invalid domain %q", value)
			}
			for _, r := range label {
				if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
					return "", fmt.Errorf("invalid domain %q", value)
				}
			}
		}
		return d, nil
	default:
		return "", fmt.Errorf("unknown rule kind %q", kind)
	}
}

// targetKind classifies a scan target string: IP literal → "ip", anything
// else is treated as a hostname → "domain" (callers resolve DNS separately).
func targetKind(target string) string {
	if ip := net.ParseIP(strings.TrimSpace(target)); ip != nil {
		return "ip"
	}
	return "domain"
}

// MatchResult describes why a target is or is not allowed.
type MatchResult struct {
	Allowed bool
	Reason  string
}

// Check evaluates a single target (IP literal or hostname) against the rule
// set. Default deny; an explicit deny on any matching rule wins over allows.
// CIDR rules match IP literals only (a hostname must first be resolved — the
// caller supplies resolved IPs via CheckIP for the resolved-address pass).
func Check(target string, rules []Rule) MatchResult {
	target = strings.TrimSpace(target)
	if target == "" {
		return MatchResult{Allowed: false, Reason: "empty target"}
	}
	kind := targetKind(target)
	if kind == "ip" {
		return checkIP(target, rules)
	}
	return checkDomain(target, rules)
}

// CheckIP evaluates an IP literal against ip/cidr rules. Used both for direct
// IP targets and for every resolved address of a hostname target.
func CheckIP(ipText string, rules []Rule) MatchResult {
	ip := net.ParseIP(strings.TrimSpace(ipText))
	if ip == nil {
		return MatchResult{Allowed: false, Reason: fmt.Sprintf("invalid IP %q", ipText)}
	}
	return checkIP(ip.String(), rules)
}

func checkIP(canonical string, rules []Rule) MatchResult {
	ip := net.ParseIP(canonical)
	var allowMatch, denyMatch *Rule
	for i := range rules {
		r := &rules[i]
		if !r.Active {
			continue
		}
		switch r.Kind {
		case "ip":
			if r.Value == canonical {
				if r.Action == "deny" {
					denyMatch = r
				} else {
					allowMatch = r
				}
			}
		case "cidr":
			_, network, err := net.ParseCIDR(r.Value)
			if err != nil {
				continue
			}
			if network.Contains(ip) {
				if r.Action == "deny" {
					denyMatch = r
				} else {
					allowMatch = r
				}
			}
		}
	}
	if denyMatch != nil {
		return MatchResult{Allowed: false, Reason: fmt.Sprintf("denied by %s rule %q", denyMatch.Kind, denyMatch.Value)}
	}
	if allowMatch != nil {
		return MatchResult{Allowed: true, Reason: fmt.Sprintf("allowed by %s rule %q", allowMatch.Kind, allowMatch.Value)}
	}
	return MatchResult{Allowed: false, Reason: "no matching allow rule (default deny)"}
}

func checkDomain(host string, rules []Rule) MatchResult {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	var allowMatch, denyMatch *Rule
	for i := range rules {
		r := &rules[i]
		if !r.Active || r.Kind != "domain" {
			continue
		}
		if domainMatches(host, r.Value) {
			if r.Action == "deny" {
				denyMatch = r
			} else {
				allowMatch = r
			}
		}
	}
	if denyMatch != nil {
		return MatchResult{Allowed: false, Reason: fmt.Sprintf("denied by domain rule %q", denyMatch.Value)}
	}
	if allowMatch != nil {
		return MatchResult{Allowed: true, Reason: fmt.Sprintf("allowed by domain rule %q", allowMatch.Value)}
	}
	return MatchResult{Allowed: false, Reason: "no matching domain allow rule (default deny)"}
}

// domainMatches reports whether host equals the rule domain or is a
// subdomain of it (rule "example.com" matches "www.example.com").
func domainMatches(host, ruleDomain string) bool {
	if host == ruleDomain {
		return true
	}
	return strings.HasSuffix(host, "."+ruleDomain)
}
