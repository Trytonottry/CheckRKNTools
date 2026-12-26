package main

import (
	"context"
	"encoding/binary"
	"net"
	"strings"
	"syscall"
	"testing"

	"ip_checker/pkg/models"
)

// buildDNSResponse constructs a minimal DNS response packet for tests.
// question is the wire-format question section (name + qtype + qclass).
func buildDNSResponse(id uint16, rcode uint8, tc bool, question []byte, answers []dnsTestAnswer) []byte {
	var msg []byte
	hdr := make([]byte, dnsHeaderLen)
	binary.BigEndian.PutUint16(hdr[0:2], id)
	flags := uint16(0x8000) | uint16(rcode) // QR + RCODE
	if tc {
		flags |= 0x0200
	}
	binary.BigEndian.PutUint16(hdr[2:4], flags)
	binary.BigEndian.PutUint16(hdr[4:6], 1) // QDCOUNT
	binary.BigEndian.PutUint16(hdr[6:8], uint16(len(answers)))
	msg = append(msg, hdr...)
	msg = append(msg, question...)
	for _, a := range answers {
		// name: pointer to question name at offset 12
		msg = append(msg, 0xc0, 0x0c)
		th := make([]byte, 10)
		binary.BigEndian.PutUint16(th[0:2], a.rtype)
		binary.BigEndian.PutUint16(th[2:4], 1) // IN
		binary.BigEndian.PutUint32(th[4:8], uint32(a.ttl))
		binary.BigEndian.PutUint16(th[8:10], uint16(len(a.rdata)))
		msg = append(msg, th...)
		msg = append(msg, a.rdata...)
	}
	return msg
}

type dnsTestAnswer struct {
	rtype uint16
	ttl   uint32
	rdata []byte
}

func dnsQuestionWire(t *testing.T, name string, qtype uint16) []byte {
	t.Helper()
	nw, err := encodeDNSName(name)
	if err != nil {
		t.Fatal(err)
	}
	q := append([]byte{}, nw...)
	q = append(q, byte(qtype>>8), byte(qtype), 0x00, 0x01)
	return q
}

func TestEncodeDNSName(t *testing.T) {
	got, err := encodeDNSName("example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0}
	if string(got) != string(want) {
		t.Fatalf("encodeDNSName = %v, want %v", got, want)
	}
	if _, err := encodeDNSName(""); err == nil {
		t.Error("empty name must fail")
	}
	if _, err := encodeDNSName(strings.Repeat("a", 64) + ".com"); err == nil {
		t.Error("label >63 must fail")
	}
}

func TestParseDNSResponseA(t *testing.T) {
	q := dnsQuestionWire(t, "example.com", 1)
	ip := net.ParseIP("93.184.216.34").To4()
	msg := buildDNSResponse(0x1234, 0, false, q, []dnsTestAnswer{
		{rtype: 1, ttl: 300, rdata: ip},
	})
	res, err := parseDNSResponse(msg, q, "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if res.ResponseCode != "NOERROR" {
		t.Fatalf("rcode = %q", res.ResponseCode)
	}
	if len(res.Answers) != 1 {
		t.Fatalf("answers = %d", len(res.Answers))
	}
	a := res.Answers[0]
	if a.Type != "A" || a.Value != "93.184.216.34" || a.TTL != 300 {
		t.Fatalf("answer = %+v", a)
	}
	if a.Name != "" && !strings.HasSuffix(a.Name, "example.com") {
		t.Fatalf("answer name = %q", a.Name)
	}
}

func TestParseDNSResponseNXDOMAIN(t *testing.T) {
	q := dnsQuestionWire(t, "nonexistent.example", 1)
	msg := buildDNSResponse(0x1, 3, false, q, nil)
	res, err := parseDNSResponse(msg, q, "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if res.ResponseCode != "NXDOMAIN" {
		t.Fatalf("rcode = %q, want NXDOMAIN", res.ResponseCode)
	}
	if len(res.Answers) != 0 {
		t.Fatalf("answers = %d", len(res.Answers))
	}
}

func TestParseDNSResponseSERVFAILREFUSED(t *testing.T) {
	for _, tc := range []struct {
		rcode uint8
		want  string
	}{{2, "SERVFAIL"}, {5, "REFUSED"}, {0, "NOERROR"}} {
		q := dnsQuestionWire(t, "x.com", 1)
		msg := buildDNSResponse(0x2, tc.rcode, false, q, nil)
		res, err := parseDNSResponse(msg, q, "9.9.9.9")
		if err != nil {
			t.Fatal(err)
		}
		if res.ResponseCode != tc.want {
			t.Fatalf("rcode %d -> %q, want %q", tc.rcode, res.ResponseCode, tc.want)
		}
	}
}

func TestParseDNSResponseTruncated(t *testing.T) {
	q := dnsQuestionWire(t, "big.example", 16)
	msg := buildDNSResponse(0x9, 0, true, q, nil)
	res, err := parseDNSResponse(msg, q, "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated {
		t.Fatal("TC bit not detected")
	}
}

func TestParseDNSResponseMalformed(t *testing.T) {
	if _, err := parseDNSResponse([]byte{0x00}, nil, "1.1.1.1"); err == nil {
		t.Error("short packet must fail")
	}
	// QR bit clear
	bad := make([]byte, dnsHeaderLen)
	binary.BigEndian.PutUint16(bad[2:4], 0x0000)
	if _, err := parseDNSResponse(bad, nil, "1.1.1.1"); err == nil {
		t.Error("non-response must fail")
	}
}

func TestParseDNSResponseAAAAandMX(t *testing.T) {
	q := dnsQuestionWire(t, "example.com", 28)
	v6 := net.ParseIP("2606:2800:220:1:248:1893:25c8:1946").To16()
	msg := buildDNSResponse(0x7, 0, false, q, []dnsTestAnswer{
		{rtype: 28, ttl: 60, rdata: v6},
	})
	res, err := parseDNSResponse(msg, q, "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if res.Answers[0].Type != "AAAA" || !strings.Contains(res.Answers[0].Value, "2606:") {
		t.Fatalf("aaaa answer = %+v", res.Answers[0])
	}
}

func TestClassifyDNSErrorDetailed(t *testing.T) {
	tests := []struct {
		name, prefix, stage, wantType, wantCode, wantStage string
		err                                                error
	}{
		{"timeout", "DNS_TIMEOUT", "DNS_UDP_EXCHANGE", "DNS_TIMEOUT", "ETIMEDOUT", "DNS_UDP_EXCHANGE", &net.OpError{Op: "read", Net: "udp", Err: syscall.ETIMEDOUT}},
		{"refused", "CONNECTION_REFUSED", "DNS_TCP_EXCHANGE", "CONNECTION_REFUSED", "ECONNREFUSED", "DNS_TCP_EXCHANGE", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}},
		{"malformed", "", "DNS_UDP_EXCHANGE", "DNS_MALFORMED_RESPONSE", "MALFORMED_RESPONSE", "DNS_RESPONSE_PARSE", errDNSMalformed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.err
			if tt.prefix != "" {
				err = classifyDNSError(err)
			}
			got := classifyDNSErrorDetailed(err, tt.stage)
			if got.ErrorType != tt.wantType || got.ErrorCode != tt.wantCode || got.ErrorStage != tt.wantStage {
				t.Fatalf("classification = %+v", got)
			}
			if got.ErrorDetail != err.Error() {
				t.Fatalf("detail = %q, want %q", got.ErrorDetail, err.Error())
			}
		})
	}
}

func TestClassifyDNSError(t *testing.T) {
	if err := classifyDNSError(context.DeadlineExceeded); err == nil || !strings.HasPrefix(err.Error(), "DNS_TIMEOUT") {
		t.Fatalf("deadline -> %v", err)
	}
	// Connection refused must stay distinct from timeout.
	refused := &net.OpError{Op: "dial", Net: "udp", Err: syscall.ECONNREFUSED}
	err := classifyDNSError(refused)
	if err == nil || !strings.HasPrefix(err.Error(), "CONNECTION_REFUSED") {
		t.Fatalf("conn refused -> %v", err)
	}
	unreach := &net.OpError{Op: "dial", Net: "udp", Err: syscall.ENETUNREACH}
	err = classifyDNSError(unreach)
	if err == nil || !strings.HasPrefix(err.Error(), "NETWORK_UNREACHABLE") {
		t.Fatalf("net unreachable -> %v", err)
	}
	timeout := &net.OpError{Op: "read", Net: "udp", Err: timeoutErr{}}
	err = classifyDNSError(timeout)
	if err == nil || !strings.HasPrefix(err.Error(), "DNS_TIMEOUT") {
		t.Fatalf("timeout -> %v", err)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestExecuteDNSJobValidatesSpec(t *testing.T) {
	a := &agentRuntime{}
	a.state.AgentID = "agent-1"
	job := models.ScanJob{
		ID: "j1", Attempt: 1,
		Spec: models.ScanJobSpec{
			Kind: models.ProbeKindDNS, DNSQueryName: "example.com",
			DNSQueryType: "A", DNSResolver: "999.1.1.1", Timeout: "3s", RunTimeout: "5m",
		},
	}
	if _, err := a.executeDNSJob(context.Background(), job, nil); err == nil {
		t.Fatal("invalid resolver must fail")
	}
	job.Spec.DNSResolver = "8.8.8.8"
	job.Spec.DNSQueryType = "BOGUS"
	if _, err := a.executeDNSJob(context.Background(), job, nil); err == nil {
		t.Fatal("invalid query type must fail")
	}
}

func TestExecuteScanJobDispatchesDNS(t *testing.T) {
	a := &agentRuntime{}
	a.state.AgentID = "agent-1"
	job := models.ScanJob{
		ID: "j2", Attempt: 3,
		Spec: models.ScanJobSpec{
			Kind: models.ProbeKindDNS, DNSQueryName: "example.com",
			DNSQueryType: "A", DNSResolver: "203.0.113.1", // TEST-NET-3, unroutable
			Timeout: "100ms", RunTimeout: "1m",
		},
	}
	// An exchange failure is a completed measurement with a typed DNS error,
	// not a failed job that discards the observation.
	payload, err := a.executeScanJob(context.Background(), job, nil)
	if err != nil {
		t.Fatalf("DNS transport failure must be reported as an observation: %v", err)
	}
	if len(payload.Results) != 1 || len(payload.Results[0].Observations) != 1 {
		t.Fatalf("expected one DNS result and observation, got %+v", payload.Results)
	}
	probe := payload.Results[0]
	if probe.MethodologyVersion != methodologyVersion {
		t.Fatalf("DNS result methodology version = %q, want %q", probe.MethodologyVersion, methodologyVersion)
	}
	if probe.ObservedAt == nil || probe.ObservedAt.IsZero() {
		t.Fatal("DNS result must persist its observation timestamp")
	}
	for key, want := range map[string]string{
		"config_schema":       runConfigSchema,
		"methodology_version": methodologyVersion,
		"probe":               models.ProbeKindDNS,
		"job_kind":            models.ProbeKindDNS,
	} {
		if got := payload.RunConfig[key]; got != want {
			t.Errorf("run_config[%s] = %q, want %q", key, got, want)
		}
	}
	dns := payload.Results[0].Observations[0].DNS
	if dns == nil {
		t.Fatal("DNS observation missing")
	}
	if dns.Error == "" && dns.ResponseCode == "" {
		t.Fatalf("DNS observation has neither response code nor error: %+v", dns)
	}
	if dns.Error != "" && (dns.ErrorType == "" || dns.ErrorCode == "" || dns.ErrorStage == "" || dns.ErrorDetail == "") {
		t.Fatalf("DNS error metadata is incomplete: %+v", dns)
	}
}
