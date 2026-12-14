package db

import (
	"encoding/base64"
	"regexp"
	"strings"
	"testing"
)

func TestNewSecretIsHighEntropyAndPrefixed(t *testing.T) {
	first, err := newSecret("enr")
	if err != nil {
		t.Fatal(err)
	}
	second, err := newSecret("enr")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("generated secrets must be unique")
	}
	if len(first) < 40 || first[:4] != "enr_" {
		t.Fatalf("unexpected secret format: %q", first)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(first[4:])
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 32 {
		t.Fatalf("secret contains %d random bytes, want 32", len(decoded))
	}
}

func TestValidAgentToken(t *testing.T) {
	token := "agt_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	if !validAgentToken(token) {
		t.Fatal("expected 32-byte URL-safe token to be accepted")
	}
	for _, invalid := range []string{"", "agt_short", "agt_!!!", "wrong_prefix_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"} {
		if validAgentToken(invalid) {
			t.Errorf("expected token %q to be rejected", invalid)
		}
	}
}

func TestNewUUIDIsRFC4122Shape(t *testing.T) {
	id, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(id) {
		t.Fatalf("invalid UUID: %s", id)
	}
}

func TestHashSecretDoesNotStorePlaintext(t *testing.T) {
	secret := "agt_synthetic-test-secret-do-not-use"
	hash := hashSecret(secret)
	if string(hash[:]) == secret {
		t.Fatal("hash unexpectedly equals plaintext")
	}
	if hash != hashSecret(secret) {
		t.Fatal("same secret must produce stable lookup hash")
	}
}

func TestEnrollmentRequestIDValidation(t *testing.T) {
	valid := "123e4567-e89b-42d3-a456-426614174000"
	if !agentRequestIDPattern.MatchString(valid) {
		t.Fatalf("expected generated UUID to be valid")
	}
	if agentRequestIDPattern.MatchString("not-a-uuid") {
		t.Fatal("expected malformed request ID to be invalid")
	}
}

func TestAgentNameValidation(t *testing.T) {
	valid := []string{"home-isp-01", "agent_2", "lab.edge"}
	for _, name := range valid {
		if !agentNamePattern.MatchString(name) {
			t.Errorf("expected %q to be valid", name)
		}
	}
	invalid := []string{"", "-starts-with-dash", "contains space", "name/with/slash", strings.Repeat("a", 65)}
	for _, name := range invalid {
		if agentNamePattern.MatchString(name) {
			t.Errorf("expected %q to be invalid", name)
		}
	}
}

func TestValidatePublicIP(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		ipv4    bool
		wantErr bool
	}{
		{name: "public IPv4", value: "8.8.8.8", ipv4: true},
		{name: "public IPv6", value: "2001:4860:4860::8888", ipv4: false},
		{name: "empty optional", value: "", ipv4: true},
		{name: "private IPv4", value: "192.168.1.1", ipv4: true, wantErr: true},
		{name: "wrong family", value: "2001:4860:4860::8888", ipv4: true, wantErr: true},
		{name: "invalid", value: "not-an-ip", ipv4: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePublicIP(tt.value, tt.ipv4)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validatePublicIP(%q) error=%v wantErr=%v", tt.value, err, tt.wantErr)
			}
		})
	}
}
