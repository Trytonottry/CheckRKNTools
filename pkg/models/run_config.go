package models

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Probe kinds name the measurement a job asks an agent to perform. A job
// without a kind is a legacy TCP/TLS job; the server leaves the field out for
// it, so agents that predate the field keep working.
const (
	ProbeKindTCPTLS = "tcp_tls"
	ProbeKindDNS    = "dns"
)

// ObservationSchemaVersion is the layout version of results.observations.
// Increase it only when an existing key changes meaning; adding keys does not
// need a new version because readers must ignore keys they do not know.
const ObservationSchemaVersion = 1

var knownProbeKinds = map[string]struct{}{
	ProbeKindTCPTLS: {},
	ProbeKindDNS:    {},
}

// IsKnownProbeKind reports whether this build can run, validate and store the
// given kind. An agent that does not know a kind rejects the job instead of
// running something else in its place.
func IsKnownProbeKind(kind string) bool {
	_, ok := knownProbeKinds[kind]
	return ok
}

// SupportedProbeKinds returns the sorted list of probe kinds this build can
// execute. Agents advertise it in heartbeat metadata so the server leases only
// compatible jobs.
func SupportedProbeKinds() []string {
	kinds := make([]string, 0, len(knownProbeKinds))
	for kind := range knownProbeKinds {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	return kinds
}

// EffectiveKind returns the job's probe kind with the legacy default applied.
func (s ScanJobSpec) EffectiveKind() string {
	kind := strings.ToLower(strings.TrimSpace(s.Kind))
	if kind == "" {
		return ProbeKindTCPTLS
	}
	return kind
}

// Limits for the run configuration stored next to each scan.
const (
	MaxRunConfigEntries  = 64
	MaxRunConfigKeyLen   = 64
	MaxRunConfigValueLen = 512
)

// ValidateRunConfig checks the effective scanner configuration an agent
// reports with a result. It is stored as JSONB, so it must stay small and free
// of characters PostgreSQL cannot hold in a JSON string (NUL in particular).
func ValidateRunConfig(config map[string]string) error {
	if len(config) > MaxRunConfigEntries {
		return fmt.Errorf("run_config has %d entries; the limit is %d", len(config), MaxRunConfigEntries)
	}
	for key, value := range config {
		if key == "" || len(key) > MaxRunConfigKeyLen {
			return fmt.Errorf("run_config key %q must be 1..%d bytes", truncateForError(key), MaxRunConfigKeyLen)
		}
		if !validRunConfigKey(key) {
			return fmt.Errorf("run_config key %q may only contain letters, digits, '_', '-' and '.'", truncateForError(key))
		}
		if len(value) > MaxRunConfigValueLen {
			return fmt.Errorf("run_config value for %q is longer than %d bytes", key, MaxRunConfigValueLen)
		}
		if !utf8.ValidString(value) {
			return fmt.Errorf("run_config value for %q is not valid UTF-8", key)
		}
		for _, r := range value {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("run_config value for %q contains a control character", key)
			}
		}
	}
	return nil
}

func truncateForError(s string) string {
	if len(s) > 40 {
		return strings.ToValidUTF8(s[:40], "") + "..."
	}
	return s
}

// SanitizeRunConfig returns a copy of config that always passes
// ValidateRunConfig. Agents call it before sending a report: the server rejects
// an invalid run_config, and recording how a run was configured must never cost
// the measurements themselves. Entries with unusable keys are dropped, bad
// bytes in values become '?', long values are cut, and when there are too many
// entries the alphabetically first ones are kept.
func SanitizeRunConfig(config map[string]string) map[string]string {
	if len(config) == 0 {
		return nil
	}
	keys := make([]string, 0, len(config))
	for key := range config {
		if validRunConfigKey(key) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if len(keys) > MaxRunConfigEntries {
		keys = keys[:MaxRunConfigEntries]
	}
	clean := make(map[string]string, len(keys))
	for _, key := range keys {
		value := strings.ToValidUTF8(config[key], "?")
		value = strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return '?'
			}
			return r
		}, value)
		if len(value) > MaxRunConfigValueLen {
			value = strings.ToValidUTF8(value[:MaxRunConfigValueLen], "")
		}
		clean[key] = value
	}
	if len(clean) == 0 {
		return nil
	}
	return clean
}

func validRunConfigKey(key string) bool {
	if key == "" || len(key) > MaxRunConfigKeyLen {
		return false
	}
	for _, r := range key {
		ok := r == '_' || r == '-' || r == '.' ||
			(r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !ok {
			return false
		}
	}
	return true
}
