package models

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestScanJobSpecKindDefaultsToLegacyTCPTLS(t *testing.T) {
	spec := validJobSpec()
	if got := spec.EffectiveKind(); got != ProbeKindTCPTLS {
		t.Fatalf("empty kind resolves to %q, want %q", got, ProbeKindTCPTLS)
	}
	spec.Kind = "  TCP_TLS "
	if got := spec.EffectiveKind(); got != ProbeKindTCPTLS {
		t.Fatalf("kind is not normalized: %q", got)
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("known kind rejected: %v", err)
	}
}

func TestScanJobSpecRejectsUnknownKind(t *testing.T) {
	spec := validJobSpec()
	spec.Kind = "bogo"
	err := spec.Validate()
	if err == nil || !strings.Contains(err.Error(), "unsupported probe kind") {
		t.Fatalf("unknown kind must be rejected, got %v", err)
	}
}

func TestScanJobSpecAcceptsDNS(t *testing.T) {
	spec := ScanJobSpec{
		Kind:         ProbeKindDNS,
		DNSQueryName: "example.com",
		DNSQueryType: "A",
		DNSResolver:  "8.8.8.8",
		Timeout:      "3s",
		RunTimeout:   "5m",
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("valid DNS spec rejected: %v", err)
	}
}

// Agents that predate the field must see exactly the job they saw before, so
// the legacy kind is never written to JSON.
func TestLegacyScanJobSpecJSONHasNoKindKey(t *testing.T) {
	data, err := json.Marshal(validJobSpec())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"kind"`) {
		t.Fatalf("legacy spec serializes a kind key: %s", data)
	}
	var decoded ScanJobSpec
	if err := json.Unmarshal([]byte(`{"profile":"quick","targets":["8.8.8.8"],"ports":[443],"timeout":"3s","workers":1,"run_timeout":"5m","future_field":1}`), &decoded); err != nil {
		t.Fatalf("spec with an unknown field must decode: %v", err)
	}
	if decoded.EffectiveKind() != ProbeKindTCPTLS {
		t.Fatalf("spec without kind is not treated as legacy: %q", decoded.EffectiveKind())
	}
}

func TestValidateRunConfig(t *testing.T) {
	valid := map[string]string{"timeout": "3s", "targetDomain": "example.com", "schema": "1", "a.b-c_d": "x"}
	if err := ValidateRunConfig(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := ValidateRunConfig(nil); err != nil {
		t.Fatalf("nil config must be allowed: %v", err)
	}

	tooMany := make(map[string]string)
	for i := 0; i <= MaxRunConfigEntries; i++ {
		tooMany["k"+string(rune('a'+i%26))+strings.Repeat("x", i/26)] = "v"
	}
	cases := map[string]map[string]string{
		"too many entries": tooMany,
		"empty key":        {"": "v"},
		"long key":         {strings.Repeat("k", MaxRunConfigKeyLen+1): "v"},
		"bad key chars":    {"has space": "v"},
		"long value":       {"k": strings.Repeat("v", MaxRunConfigValueLen+1)},
		"nul in value":     {"k": "a\x00b"},
		"newline in value": {"k": "a\nb"},
		"invalid utf8":     {"k": "\xff\xfe"},
	}
	for name, config := range cases {
		if err := ValidateRunConfig(config); err == nil {
			t.Errorf("%s: config should be rejected", name)
		}
	}
}

func TestSanitizeRunConfigAlwaysProducesValidConfig(t *testing.T) {
	many := make(map[string]string)
	for i := 0; i < MaxRunConfigEntries+20; i++ {
		many[fmt.Sprintf("key%03d", i)] = "v"
	}
	dirty := map[string]string{
		"speed_url": "https://example.com/" + strings.Repeat("a", 2000),
		"nul":       "a\x00b",
		"newline":   "line1\nline2",
		"bad utf8":  "dropped: key has a space",
		"":          "dropped: empty key",
		"utf8":      "\xff\xfeok",
		"multibyte": strings.Repeat("я", MaxRunConfigValueLen),
		"ok":        "kept",
		strings.Repeat("k", MaxRunConfigKeyLen+1): "dropped: long key",
	}
	for name, input := range map[string]map[string]string{"dirty": dirty, "many": many} {
		clean := SanitizeRunConfig(input)
		if err := ValidateRunConfig(clean); err != nil {
			t.Fatalf("%s: sanitized config is invalid: %v", name, err)
		}
	}
	clean := SanitizeRunConfig(dirty)
	if clean["ok"] != "kept" {
		t.Fatalf("valid entry was changed: %q", clean["ok"])
	}
	if _, present := clean["bad utf8"]; present {
		t.Fatal("entry with an invalid key must be dropped")
	}
	if clean["nul"] != "a?b" || clean["newline"] != "line1?line2" {
		t.Fatalf("control characters were not replaced: %q %q", clean["nul"], clean["newline"])
	}
	if len(clean["speed_url"]) != MaxRunConfigValueLen || len(clean["multibyte"]) > MaxRunConfigValueLen {
		t.Fatalf("long values were not cut: %d, %d", len(clean["speed_url"]), len(clean["multibyte"]))
	}
	if got := SanitizeRunConfig(many); len(got) != MaxRunConfigEntries {
		t.Fatalf("kept %d entries, want %d", len(got), MaxRunConfigEntries)
	}
	if SanitizeRunConfig(nil) != nil || SanitizeRunConfig(map[string]string{}) != nil {
		t.Fatal("empty input must give nil")
	}
}
