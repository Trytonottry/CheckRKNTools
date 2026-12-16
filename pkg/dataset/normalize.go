package dataset

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// RecordKind is the canonical normalized record type produced by dataset
// ingestion adapters.
type RecordKind string

const (
	KindIP     RecordKind = "ip"
	KindCIDR   RecordKind = "cidr"
	KindDomain RecordKind = "domain"
)

// Record is one normalized entry extracted from an external dataset
// snapshot. Value holds the canonical form (IP literal, CIDR string, or
// normalized domain); SourceValue preserves the original line.
type Record struct {
	Kind         RecordKind `json:"kind"`
	Value        string     `json:"value"`
	SourceValue  string     `json:"source_value"`
	SourceLine   int        `json:"source_line"`
	NormalizedBy string     `json:"normalized_by"`
}

var domainLabelPattern = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$`)

// NormalizeRecord classifies one line from a dataset file. Comments and
// blank lines return (nil, nil). Unknown or malformed lines return an error
// so adapters can record them instead of silently discarding them. Nothing
// is resolved or validated against the network.
func NormalizeRecord(raw string) (*Record, error) {
	line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
	if line == "" {
		return nil, nil
	}
	rec := &Record{SourceValue: raw, NormalizedBy: "NormalizeRecord"}
	if strings.Contains(line, "/") {
		prefix, err := netip.ParsePrefix(line)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", line, err)
		}
		rec.Kind = KindCIDR
		rec.Value = prefix.Masked().String()
		return rec, nil
	}
	if ip, err := netip.ParseAddr(line); err == nil {
		rec.Kind = KindIP
		rec.Value = ip.String()
		return rec, nil
	}
	// A dotted-quad-looking line that is not a valid IP must not fall through
	// to domain classification (numeric-only labels would otherwise pass).
	if strings.Contains(line, ".") && isAllDigitsDots(line) {
		return nil, fmt.Errorf("invalid IP address %q", line)
	}
	if domain, ok := normalizeDomainName(line); ok {
		rec.Kind = KindDomain
		rec.Value = domain
		return rec, nil
	}
	return nil, fmt.Errorf("unsupported record %q", line)
}

func isAllDigitsDots(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

func normalizeDomainName(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if s == "" || len(s) > 253 {
		return "", false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || !domainLabelPattern.MatchString(label) {
			return "", false
		}
	}
	return s, true
}

// ParsePortList parses a comma-separated port list into validated ports.
func ParsePortList(text string) ([]int, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var ports []int
	seen := make(map[int]struct{})
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		port, err := strconv.Atoi(part)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("invalid port %q", part)
		}
		if _, ok := seen[port]; ok {
			return nil, fmt.Errorf("duplicate port %d", port)
		}
		seen[port] = struct{}{}
		ports = append(ports, port)
	}
	return ports, nil
}

// IsPublicIP reports whether ip is a globally routable unicast address.
// Used to document (not enforce) dataset record semantics; measurement
// target authorization is a separate policy layer.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	parsed, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return parsed.IsGlobalUnicast() && !parsed.IsPrivate()
}
