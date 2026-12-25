package models

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// ============== Тесты структуры Observation ==============

func TestObservationJSONRoundtrip(t *testing.T) {
	// Простое наблюдение DNS
	obs := Observation{
		Protocol:  "dns",
		Direction: "outbound",
		StartedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		DNS: &DNSObservation{
			Type:         "A",
			Name:         "example.com",
			Answers:      []DNSAnswer{{Name: "example.com", Type: "A", Value: "93.184.216.34", TTL: 300}},
			ResponseCode: "NOERROR",
			Resolver:     "8.8.8.8",
			TimingMs:     10,
		},
	}

	data, err := json.Marshal(obs)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var parsed Observation
	err = json.Unmarshal(data, &parsed)
	if err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if parsed.DNS.Name != obs.DNS.Name {
		t.Errorf("Name mismatch: got %s, want %s", parsed.DNS.Name, obs.DNS.Name)
	}
}

func TestObservationTLSHandshakeSuccess(t *testing.T) {
	obs := Observation{
		Protocol:  "tls",
		Direction: "outbound",
		StartedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		TLS: &TLObservation{
			Version:        "TLSv1.3",
			CipherSuite:    "TLS_AES_256_GCM_SHA384",
			Protocol:       "HTTP/1.1",
			ServerName:     "example.com",
			CertChainValid: true,
			HandshakeMs:    120,
		},
	}

	if obs.TLS.Version != "TLSv1.3" {
		t.Errorf("Version mismatch: got %s", obs.TLS.Version)
	}
}

func TestObservationHTTPSuccess(t *testing.T) {
	obs := Observation{
		Protocol:  "http",
		Direction: "outbound",
		StartedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		HTTP: &HTTPObservation{
			Method:      "GET",
			URL:         "https://example.com",
			Status:      200,
			Headers:     map[string]string{"Content-Type": "text/html"},
			BodySize:    1024,
			Redirects:   []string{"https://www.example.com/"},
			HandshakeMs: 100,
			TransferMs:  50,
		},
	}

	if len(obs.HTTP.Redirects) != 1 {
		t.Errorf("Redirects count mismatch: got %d", len(obs.HTTP.Redirects))
	}
}

func TestObservationUDPSuccess(t *testing.T) {
	obs := Observation{
		Protocol:  "udp",
		Direction: "outbound",
		StartedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		UDP: &UDPObservation{
			Destination: "8.8.8.8:53",
			PayloadSize: 64,
			Response:    []byte{0x00, 0x01},
			Retransmits: 0,
			TimingMs:    30,
		},
	}

	if obs.UDP.Retransmits != 0 {
		t.Errorf("Retransmits mismatch: got %d", obs.UDP.Retransmits)
	}
}

func TestObservationTCPConnection(t *testing.T) {
	obs := Observation{
		Protocol:  "tcp",
		Direction: "outbound",
		StartedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		TCP: &TCPObservation{
			Destination: "1.1.1.1:443",
			Success:     true,
			ConnectMs:   25,
			SYNACKMs:    15,
			LastByteMs:  25,
		},
	}

	if !obs.TCP.Success {
		t.Error("TCP should be successful")
	}
}

func TestObservationSpeedTest(t *testing.T) {
	obs := Observation{
		Protocol:  "stream",
		Direction: "outbound",
		StartedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		Stream: &StreamObservation{
			URL:            "https://example.com/test",
			ControlURL:     "https://control.example.com/test",
			DownloadKiBps:  1024,
			ControlKiBps:   2048,
			Throttled:      false,
			BytesDown:      1024 * 1024,
			Reset:          false,
			Retransmission: 0.5,
			DurationMs:     5000,
		},
	}

	if obs.Stream.DownloadKiBps != 1024 {
		t.Errorf("DownloadKiBps mismatch: got %.0f", obs.Stream.DownloadKiBps)
	}
}

func TestObservationEmptyObservation(t *testing.T) {
	obs := Observation{
		Protocol:  "unknown",
		Direction: "inbound",
		StartedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
	}

	data, err := json.Marshal(obs)
	if err != nil {
		t.Fatalf("Marshal empty observation failed: %v", err)
	}

	// Пустой JSON должен быть валиден
	var parsed Observation
	err = json.Unmarshal(data, &parsed)
	if err != nil {
		t.Fatalf("Unmarshal empty observation failed: %v", err)
	}
}

// ============== Тесты совместимости с ProbeResult ==============

func TestProbeResultContainsObservations(t *testing.T) {
	// Проверяем, что ProbeResult имеет поле Observations
	result := ProbeResult{
		IP:        "93.184.216.34",
		Port:      443,
		IsAlive:   true,
		ErrorType: "",
		Observations: []Observation{
			{
				Protocol:  "tls",
				Direction: "outbound",
				TLS: &TLObservation{
					Version: "TLSv1.3",
				},
			},
		},
	}

	if len(result.Observations) != 1 {
		t.Errorf("Observations count mismatch: got %d", len(result.Observations))
	}

	if result.Observations[0].TLS.Version != "TLSv1.3" {
		t.Errorf("TLS version mismatch: got %s", result.Observations[0].TLS.Version)
	}
}

func TestProbeResultMultipleObservations(t *testing.T) {
	result := ProbeResult{
		IP:      "93.184.216.34",
		Port:    443,
		IsAlive: true,
		Observations: []Observation{
			{
				Protocol:  "tcp",
				Direction: "outbound",
				TCP: &TCPObservation{
					Destination: "93.184.216.34:443",
					Success:     true,
				},
			},
			{
				Protocol:  "tls",
				Direction: "outbound",
				TLS: &TLObservation{
					Version:     "TLSv1.3",
					CipherSuite: "TLS_AES_256_GCM_SHA384",
				},
			},
			{
				Protocol:  "http",
				Direction: "outbound",
				HTTP: &HTTPObservation{
					URL:       "https://93.184.216.34:443",
					Status:    200,
					Redirects: []string{},
				},
			},
		},
	}

	if len(result.Observations) != 3 {
		t.Errorf("Expected 3 observations, got %d", len(result.Observations))
	}
}

// ============== Тесты валидации ==============

func TestObservationProtocolValidation(t *testing.T) {
	tests := []struct {
		protocol string
		valid    bool
	}{
		{"tcp", true},
		{"tls", true},
		{"http", true},
		{"dns", true},
		{"udp", true},
		{"stream", true},
		{"icmp", true},
		{"unknown", true}, // разрешаем произвольные значения для расширяемости
		{"", false},       // пустой протокол невалиден
	}

	for _, tt := range tests {
		obs := Observation{
			Protocol:  tt.protocol,
			Direction: "outbound",
			StartedAt: time.Now(),
			TCP:       &TCPObservation{Destination: "1.1.1.1:443", Success: true},
		}

		err := obs.Validate()
		hasErr := err != nil

		if hasErr != !tt.valid {
			t.Errorf("Protocol '%s': expected valid=%v, got error=%v (err: %v)", tt.protocol, tt.valid, hasErr, err)
		}
	}
}

func TestObservationDirectionValidation(t *testing.T) {
	tests := []struct {
		direction string
		valid     bool
	}{
		{"outbound", true},
		{"inbound", true},
		{"internal", true},
		{"", false},
	}

	for _, tt := range tests {
		obs := Observation{
			Protocol:  "tcp",
			Direction: tt.direction,
			StartedAt: time.Now(),
			TCP:       &TCPObservation{Destination: "1.1.1.1:443", Success: true},
		}

		err := obs.Validate()
		hasErr := err != nil

		if hasErr != !tt.valid {
			t.Errorf("Direction '%s': expected valid=%v, got error=%v", tt.direction, tt.valid, hasErr)
		}
	}
}

// Validate requires exactly one protocol payload: an observation without data
// describes nothing, and two payloads make the protocol ambiguous.
func TestObservationRequiresExactlyOnePayload(t *testing.T) {
	base := Observation{Protocol: "tcp", Direction: "outbound", StartedAt: time.Now()}
	if err := base.Validate(); err == nil {
		t.Error("an observation without a payload must be invalid")
	}

	base.TCP = &TCPObservation{Destination: "1.1.1.1:443", Success: true}
	if err := base.Validate(); err != nil {
		t.Errorf("an observation with one payload must be valid: %v", err)
	}

	base.DNS = &DNSObservation{Type: "A", Name: "example.com", Answers: []DNSAnswer{{Name: "example.com", Type: "A", Value: "93.184.216.34", TTL: 300}}, ResponseCode: "NOERROR", Resolver: "8.8.8.8", TimingMs: 10}
	if err := base.Validate(); err == nil {
		t.Error("an observation with two payloads must be invalid")
	}
}

func TestProbeResultValidateWithEmptyIP(t *testing.T) {
	result := ProbeResult{
		IP:           "",
		Port:         443,
		IsAlive:      true,
		Observations: []Observation{},
	}

	err := result.Validate()
	if err == nil {
		t.Error("Expected error for empty IP, got nil")
	}
}

func TestProbeResultValidateWithNegativePort(t *testing.T) {
	result := ProbeResult{
		IP:           "93.184.216.34",
		Port:         -1,
		IsAlive:      true,
		Observations: []Observation{},
	}

	err := result.Validate()
	if err == nil {
		t.Error("Expected error for negative port, got nil")
	}
}

func TestProbeResultValidateWithValidObservations(t *testing.T) {
	result := ProbeResult{
		IP:      "93.184.216.34",
		Port:    443,
		IsAlive: true,
		Observations: []Observation{
			{
				Protocol:  "tcp",
				Direction: "outbound",
				TCP: &TCPObservation{
					Destination: "93.184.216.34:443",
					Success:     true,
				},
			},
		},
	}

	err := result.Validate()
	if err != nil {
		t.Errorf("Expected no error for valid result, got: %v", err)
	}
}

// Structured error metadata must survive the JSON envelope used by agent reports.
func TestTCPObservationStructuredErrorJSONRoundtrip(t *testing.T) {
	want := TCPObservation{
		Destination: "192.0.2.10:443",
		Success:     false,
		Error:       "TIMEOUT",
		ErrorType:   "TIMEOUT",
		ErrorCode:   "ETIMEDOUT",
		ErrorStage:  "TCP_CONNECT",
		ErrorDetail: "dial tcp 192.0.2.10:443: i/o timeout",
	}
	obs := Observation{
		Protocol:  "tcp",
		Direction: "outbound",
		StartedAt: time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC),
		TCP:       &want,
	}

	data, err := json.Marshal(obs)
	if err != nil {
		t.Fatalf("marshal structured TCP error: %v", err)
	}

	var got Observation
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal structured TCP error: %v", err)
	}
	if got.TCP == nil {
		t.Fatal("TCP observation missing after JSON roundtrip")
	}
	if got.TCP.ErrorType != want.ErrorType ||
		got.TCP.ErrorCode != want.ErrorCode ||
		got.TCP.ErrorStage != want.ErrorStage ||
		got.TCP.ErrorDetail != want.ErrorDetail {
		t.Fatalf("structured TCP error changed after JSON roundtrip: got %+v, want %+v", got.TCP, want)
	}
	if got.TCP.Error != want.Error {
		t.Fatalf("legacy error field changed after JSON roundtrip: got %q, want %q", got.TCP.Error, want.Error)
	}
}

// Failed TLS handshakes are valid observations even though no negotiated
// version or cipher suite exists.
func TestTLSObservationFailedHandshakeValidationAndJSONRoundtrip(t *testing.T) {
	want := TLObservation{
		Profile:    "stdlib_sni",
		Success:    false,
		Outcome:    "timeout",
		Attempts:   3,
		ServerName: "example.test",

		ErrorType:   "TIMEOUT",
		ErrorCode:   "DEADLINE_EXCEEDED",
		ErrorStage:  "TLS_HANDSHAKE",
		ErrorDetail: "read tcp 192.0.2.1:1234->192.0.2.2:443: i/o timeout",
	}
	if err := want.Validate(); err != nil {
		t.Fatalf("failed TLS observation must be valid without negotiated fields: %v", err)
	}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got TLObservation
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TLS observation changed after JSON roundtrip: got %+v, want %+v", got, want)
	}
}

func TestTLSObservationSuccessfulHandshakeRequiresNegotiatedFields(t *testing.T) {
	obs := TLObservation{Success: true, Outcome: "ok", Attempts: 1}
	if err := obs.Validate(); err == nil {
		t.Fatal("successful TLS observation without negotiated version/cipher must be invalid")
	}
	obs.Version, obs.CipherSuite = "TLSv1.3", "TLS_AES_128_GCM_SHA256"
	if err := obs.Validate(); err != nil {
		t.Fatalf("complete successful TLS observation must be valid: %v", err)
	}
}

func TestProbeResultValidatesBoundedTCPAttemptSequence(t *testing.T) {
	base := ProbeResult{
		IP: "192.0.2.1", Port: 443, IsAlive: true,
		Observations: []Observation{
			{Protocol: "tcp", Direction: "outbound", TCP: &TCPObservation{Destination: "192.0.2.1:443", Attempt: 1, Success: false, ErrorType: "TIMEOUT"}},
			{Protocol: "tcp", Direction: "outbound", TCP: &TCPObservation{Destination: "192.0.2.1:443", Attempt: 2, Success: true}},
		},
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid two-attempt result rejected: %v", err)
	}
	base.Observations = append(base.Observations, Observation{
		Protocol: "tcp", Direction: "outbound",
		TCP: &TCPObservation{Destination: "192.0.2.1:443", Attempt: 4, Success: true},
	})
	if err := base.Validate(); err == nil {
		t.Fatal("attempt count above the hard maximum must be rejected")
	}
}

func TestProbeResultRejectsDuplicateTCPAttemptNumbers(t *testing.T) {
	result := ProbeResult{
		IP: "192.0.2.1", Port: 443, IsAlive: false,
		Observations: []Observation{
			{Protocol: "tcp", Direction: "outbound", TCP: &TCPObservation{Destination: "192.0.2.1:443", Attempt: 1, Success: false, ErrorType: "TIMEOUT"}},
			{Protocol: "tcp", Direction: "outbound", TCP: &TCPObservation{Destination: "192.0.2.1:443", Attempt: 1, Success: false, ErrorType: "TIMEOUT"}},
		},
	}
	if err := result.Validate(); err == nil {
		t.Fatal("duplicate TCP attempt numbers must be rejected")
	}
}


func TestProbeResultRejectsMixedLegacyAndNumberedTCPAttempts(t *testing.T) {
	result := ProbeResult{
		IP: "192.0.2.1", Port: 443, IsAlive: true,
		Observations: []Observation{
			{Protocol: "tcp", Direction: "outbound", TCP: &TCPObservation{Destination: "192.0.2.1:443", Success: false}},
			{Protocol: "tcp", Direction: "outbound", TCP: &TCPObservation{Destination: "192.0.2.1:443", Attempt: 1, Success: true}},
		},
	}
	if err := result.Validate(); err == nil {
		t.Fatal("mixed legacy and numbered attempts must be rejected")
	}
}
