package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"ip_checker/pkg/models"
)

// DNS wire protocol constants (RFC 1035).
const (
	dnsHeaderLen   = 12
	dnsMaxUDPMsg   = 512 // classic UDP payload ceiling; EDNS is not used
	dnsMaxTCPMsg   = 65535
	dnsDefaultPort = 53
)

// dnsRecordTypes maps supported query/answer types to wire codes.
var dnsRecordTypes = map[string]uint16{
	"A":     1,
	"NS":    2,
	"CNAME": 5,
	"SOA":   6,
	"PTR":   12,
	"MX":    15,
	"TXT":   16,
	"AAAA":  28,
	"SRV":   33,
	"CAA":   257,
}

// dnsResponseCodes maps RCODE values to stored names. Each outcome stays
// distinct — a timeout or NXDOMAIN is never collapsed into a generic failure.
var dnsResponseCodes = map[uint8]string{
	0:  "NOERROR",
	1:  "FORMERR",
	2:  "SERVFAIL",
	3:  "NXDOMAIN",
	4:  "NOTIMP",
	5:  "REFUSED",
	6:  "YXDOMAIN",
	7:  "YXRRSET",
	8:  "NXRRSET",
	9:  "NOTAUTH",
	10: "NOTZONE",
}

var errDNSMalformed = errors.New("malformed dns response")

// dnsExchangeResult is the parsed outcome of one DNS exchange.
type dnsExchangeResult struct {
	ResponseCode string
	Answers      []models.DNSAnswer
	AnswerData   []byte
	Question     []byte
	QuestionSize int
	ResponseSize int
	Transport    string // "udp" or "tcp"
	Duration     time.Duration
	Truncated    bool // TC bit was set in the response
}

// executeDNSJob performs the single DNS query described by a kind=dns job
// spec and returns the report payload. It performs one exchange plus one
// UDP->TCP fallback on truncation so the result always matches the assigned
// resolver:53.
func (a *agentRuntime) executeDNSJob(ctx context.Context, job models.ScanJob, network *models.NetworkObservation) (models.ReportPayload, error) {
	var payload models.ReportPayload
	spec := job.Spec
	resolverIP := net.ParseIP(strings.TrimSpace(spec.DNSResolver))
	if resolverIP == nil {
		return payload, fmt.Errorf("invalid dns resolver %q", spec.DNSResolver)
	}
	if resolverIP.IsUnspecified() || resolverIP.IsMulticast() || resolverIP.IsLinkLocalUnicast() {
		return payload, fmt.Errorf("dns resolver %q is not a unicast address", spec.DNSResolver)
	}

	queryName := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(spec.DNSQueryName)), ".")
	qtype, ok := dnsRecordTypes[strings.ToUpper(spec.DNSQueryType)]
	if !ok {
		return payload, fmt.Errorf("unsupported dns query type %q", spec.DNSQueryType)
	}

	timeout, err := time.ParseDuration(spec.Timeout)
	if err != nil || timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	resolver := resolverIP.String()
	qnameWire, err := encodeDNSName(queryName)
	if err != nil {
		return payload, fmt.Errorf("encode dns query name: %w", err)
	}
	question := make([]byte, 0, len(qnameWire)+4)
	question = append(question, qnameWire...)
	question = append(question, byte(qtype>>8), byte(qtype), 0x00, 0x01) // IN class

	packet := make([]byte, dnsHeaderLen+len(question))
	binary.BigEndian.PutUint16(packet[0:2], uint16(time.Now().UnixNano()&0xffff)) // ID
	if spec.DNSRecursion {
		packet[2] = 0x01 // RD
	}
	copy(packet[dnsHeaderLen:], question)

	exchangeStarted := time.Now()
	startedAt := exchangeStarted.UTC()
	transport := "udp"
	errorStage := "DNS_UDP_EXCHANGE"
	var result *dnsExchangeResult
	var exchangeErr error
	if spec.DNSTCP {
		transport = "tcp"
		errorStage = "DNS_TCP_EXCHANGE"
		result, exchangeErr = dnsExchangeTCP(ctx, resolver, packet)
	} else {
		result, exchangeErr = dnsExchangeUDP(ctx, resolver, packet)
		// Truncated UDP response: retry over TCP per RFC 7766.
		if exchangeErr == nil && result.ResponseSize > 0 && result.Truncated {
			transport = "tcp"
			errorStage = "DNS_TCP_EXCHANGE"
			result, exchangeErr = dnsExchangeTCP(ctx, resolver, packet)
		}
	}

	exchangeDuration := time.Since(exchangeStarted)
	dnsObs := &models.DNSObservation{
		Type:      strings.ToUpper(spec.DNSQueryType),
		Name:      spec.DNSQueryName,
		Resolver:  resolver,
		Transport: transport,
		TimingMs:  exchangeDuration.Milliseconds(),
	}
	if exchangeErr != nil {
		classification := classifyDNSErrorDetailed(exchangeErr, errorStage)
		dnsObs.Error = classification.ErrorType
		dnsObs.ErrorType = classification.ErrorType
		dnsObs.ErrorCode = classification.ErrorCode
		dnsObs.ErrorStage = classification.ErrorStage
		dnsObs.ErrorDetail = classification.ErrorDetail
	} else if result == nil {
		dnsObs.Error = "DNS_EMPTY_RESULT"
		dnsObs.ErrorType = "DNS_EMPTY_RESULT"
		dnsObs.ErrorCode = "NO_RESULT"
		dnsObs.ErrorStage = errorStage
		dnsObs.ErrorDetail = "dns exchange produced no result"
	} else {
		dnsObs.Answers = result.Answers
		dnsObs.ResponseCode = result.ResponseCode
		dnsObs.Question = result.Question
		dnsObs.AnswerData = result.AnswerData
		if len(result.Answers) == 0 && result.ResponseCode == "" {
			dnsObs.Error = "no_response"
		}
	}
	obs := models.Observation{
		Protocol:   "dns",
		Direction:  "outbound",
		StartedAt:  startedAt,
		DurationMs: exchangeDuration.Milliseconds(),
		DNS:        dnsObs,
	}
	if err := obs.Validate(); err != nil {
		return payload, fmt.Errorf("dns observation failed validation: %w", err)
	}

	// A DNS measurement is not a liveness probe: IsAlive stays false so the
	// server-side ValidateResults contract holds and no blocking verdict can
	// be inferred from the response.
	observedAt := startedAt
	probe := models.ProbeResult{
		IP:                 resolver,
		Port:               dnsDefaultPort,
		IsAlive:            false,
		TotalMs:            float64(exchangeDuration.Milliseconds()),
		ObservedAt:         &observedAt,
		MethodologyVersion: methodologyVersion,
		Observations:       []models.Observation{obs},
	}
	payload = models.ReportPayload{
		JobID:      job.ID,
		JobAttempt: job.Attempt,
		AgentID:    a.state.AgentID,
		Timestamp:  time.Now().UTC(),
		Results:    []models.ProbeResult{probe},
		RunConfig:  runConfigForReport(nil, spec),
	}
	if network != nil {
		if network.PublicIPv4 != "" {
			payload.SourceIP = network.PublicIPv4
		} else {
			payload.SourceIP = network.PublicIPv6
		}
		payload.SourceASN = network.ASN
		payload.SourceASNOrg = network.ASNOrg
		payload.SourceOrg = network.ASNOrg
		payload.SourceProviderLabel = network.ProviderLabel
		payload.SourceNetworkObservedAt = network.ObservedAt.UTC()
	}
	return payload, nil
}

// dnsExchangeUDP sends the query over UDP to resolver:53 and parses the reply.
func dnsExchangeUDP(ctx context.Context, resolver string, packet []byte) (*dnsExchangeResult, error) {
	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", net.JoinHostPort(resolver, "53"))
	if err != nil {
		return nil, classifyDNSError(err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(packet); err != nil {
		return nil, classifyDNSError(err)
	}
	buf := make([]byte, dnsMaxUDPMsg)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, classifyDNSError(err)
	}
	parsed, err := parseDNSResponse(buf[:n], packet[dnsHeaderLen:], resolver)
	if err != nil {
		return nil, err
	}
	parsed.Transport = "udp"
	parsed.Duration = time.Since(start)
	return parsed, nil
}

// dnsExchangeTCP sends the query over TCP (two-byte length prefix) and parses
// the reply. Used when the spec forces TCP or when UDP returned TC=1.
func dnsExchangeTCP(ctx context.Context, resolver string, packet []byte) (*dnsExchangeResult, error) {
	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(resolver, "53"))
	if err != nil {
		return nil, classifyDNSError(err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	msg := make([]byte, 2+len(packet))
	binary.BigEndian.PutUint16(msg[0:2], uint16(len(packet)))
	copy(msg[2:], packet)
	if _, err := conn.Write(msg); err != nil {
		return nil, classifyDNSError(err)
	}
	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		return nil, classifyDNSError(err)
	}
	size := int(binary.BigEndian.Uint16(lenBuf[:]))
	if size < dnsHeaderLen || size > dnsMaxTCPMsg {
		return nil, fmt.Errorf("%w: invalid tcp dns message length %d", errDNSMalformed, size)
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return nil, classifyDNSError(err)
	}
	parsed, err := parseDNSResponse(buf, packet[dnsHeaderLen:], resolver)
	if err != nil {
		return nil, err
	}
	parsed.Transport = "tcp"
	parsed.Duration = time.Since(start)
	return parsed, nil
}

// parseDNSResponse validates and decodes a DNS response packet. It returns the
// RCODE name, decoded answer records, and raw payloads for provenance.
func parseDNSResponse(msg, question []byte, resolver string) (*dnsExchangeResult, error) {
	if len(msg) < dnsHeaderLen {
		return nil, fmt.Errorf("%w: response shorter than header", errDNSMalformed)
	}
	flags := binary.BigEndian.Uint16(msg[2:4])
	qd := int(binary.BigEndian.Uint16(msg[4:6]))
	an := int(binary.BigEndian.Uint16(msg[6:8]))
	ns := int(binary.BigEndian.Uint16(msg[8:10]))
	ar := int(binary.BigEndian.Uint16(msg[10:12]))
	if flags&0x8000 == 0 {
		return nil, fmt.Errorf("%w: response flag QR not set", errDNSMalformed)
	}
	rcode := uint8(flags & 0x000f)
	responseCode := dnsResponseCodes[rcode]
	if responseCode == "" {
		responseCode = fmt.Sprintf("RCODE%d", rcode)
	}
	res := &dnsExchangeResult{
		ResponseCode: responseCode,
		Question:     append([]byte{}, question...),
		QuestionSize: len(question),
		ResponseSize: len(msg),
		AnswerData:   append([]byte{}, msg...),
		Truncated:    flags&0x0200 != 0,
	}
	// Skip the question section: QDCOUNT entries, each a name + 4 bytes.
	off := dnsHeaderLen
	for i := 0; i < qd; i++ {
		nameEnd, err := skipDNSName(msg, off)
		if err != nil {
			return nil, err
		}
		off = nameEnd + 4 // QTYPE + QCLASS
		if off > len(msg) {
			return nil, fmt.Errorf("%w: question section overruns packet", errDNSMalformed)
		}
	}
	// Answer, authority and additional records share the same wire layout;
	// only the first ANCOUNT entries are recorded as answers.
	total := an + ns + ar
	for i := 0; i < total; i++ {
		name, recOff, err := readDNSNameAt(msg, off)
		if err != nil {
			return nil, err
		}
		if recOff+10 > len(msg) {
			return nil, fmt.Errorf("%w: record header truncated", errDNSMalformed)
		}
		rtype := binary.BigEndian.Uint16(msg[recOff : recOff+2])
		ttl := int64(int32(binary.BigEndian.Uint32(msg[recOff+4 : recOff+8])))
		rdlen := int(binary.BigEndian.Uint16(msg[recOff+8 : recOff+10]))
		rdataOff := recOff + 10
		if rdataOff+rdlen > len(msg) {
			return nil, fmt.Errorf("%w: record data truncated", errDNSMalformed)
		}
		rdata := msg[rdataOff : rdataOff+rdlen]
		off = rdataOff + rdlen
		if i >= an {
			continue
		}
		value, err := formatDNSRData(rtype, rdata, msg, rdataOff)
		if err != nil {
			value = fmt.Sprintf("<unparsed type %d>", rtype)
		}
		res.Answers = append(res.Answers, models.DNSAnswer{
			Name:  name,
			Type:  dnsTypeName(rtype),
			Value: value,
			TTL:   int(ttl),
		})
		if len(res.Answers) >= models.MaxDNSRecords {
			break
		}
	}
	return res, nil
}

// encodeDNSName converts a dotted name to wire format (length-prefixed labels).
func encodeDNSName(name string) ([]byte, error) {
	if name == "" || len(name) > 253 {
		return nil, errors.New("invalid dns name length")
	}
	var out []byte
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, fmt.Errorf("invalid dns label %q", label)
		}
		out = append(out, byte(len(label)))
		out = append(out, []byte(label)...)
	}
	return append(out, 0x00), nil
}

// skipDNSName returns the offset just past a (possibly compressed) name.
func skipDNSName(msg []byte, off int) (int, error) {
	for {
		if off >= len(msg) {
			return 0, fmt.Errorf("%w: name overruns packet", errDNSMalformed)
		}
		l := int(msg[off])
		if l&0xc0 == 0xc0 {
			if off+1 >= len(msg) {
				return 0, fmt.Errorf("%w: compressed name truncated", errDNSMalformed)
			}
			return off + 2, nil
		}
		if l == 0 {
			return off + 1, nil
		}
		off += 1 + l
	}
}

// readDNSNameAt decodes a name at off and returns the name plus the offset
// where the record's fixed fields begin (past the name, honoring compression).
func readDNSNameAt(msg []byte, off int) (string, int, error) {
	name, end, err := readDNSName(msg, off)
	if err != nil {
		return "", 0, err
	}
	return name, end, nil
}

// readDNSName decodes a (possibly compressed) domain name starting at off.
// It returns the dotted name and the offset just past the name's first
// occurrence (compression pointers terminate the local name).
func readDNSName(msg []byte, off int) (string, int, error) {
	var labels []string
	pos := off
	end := -1
	for jumps := 0; jumps < 16; jumps++ {
		if pos >= len(msg) {
			return "", 0, fmt.Errorf("%w: name overruns packet", errDNSMalformed)
		}
		l := int(msg[pos])
		if l&0xc0 == 0xc0 {
			if pos+1 >= len(msg) {
				return "", 0, fmt.Errorf("%w: compressed name truncated", errDNSMalformed)
			}
			target := int(binary.BigEndian.Uint16(msg[pos:pos+2]) & 0x3fff)
			if end < 0 {
				end = pos + 2
			}
			pos = target
			continue
		}
		if l == 0 {
			if end < 0 {
				end = pos + 1
			}
			return strings.Join(labels, "."), end, nil
		}
		pos++
		if pos+l > len(msg) {
			return "", 0, fmt.Errorf("%w: label overruns packet", errDNSMalformed)
		}
		labels = append(labels, string(msg[pos:pos+l]))
		pos += l
	}
	return "", 0, fmt.Errorf("%w: too many compression jumps", errDNSMalformed)
}

// formatDNSRData renders rdata for the answer value. Name-containing types
// resolve compression against the full message at the given absolute offset.
func formatDNSRData(rtype uint16, rdata []byte, msg []byte, rdataOff int) (string, error) {
	switch rtype {
	case 1: // A
		if len(rdata) != 4 {
			return "", errors.New("bad A rdata")
		}
		return net.IP(rdata).String(), nil
	case 28: // AAAA
		if len(rdata) != 16 {
			return "", errors.New("bad AAAA rdata")
		}
		return net.IP(rdata).String(), nil
	case 2, 5, 12: // NS, CNAME, PTR — domain names, possibly compressed
		name, _, err := readDNSName(msg, rdataOff)
		if err != nil {
			return "", err
		}
		return name, nil
	case 15: // MX — preference + exchange
		if len(rdata) < 3 {
			return "", errors.New("bad MX rdata")
		}
		pref := binary.BigEndian.Uint16(rdata[0:2])
		name, _, err := readDNSName(msg, rdataOff+2)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d %s", pref, name), nil
	case 6: // SOA — mname rname serial refresh retry expire minimum
		// Names inside rdata are read at absolute offsets into msg.
		_, end1, err := readDNSName(msg, rdataOff)
		if err != nil {
			return "", err
		}
		mname, _, err := readDNSName(msg, rdataOff)
		if err != nil {
			return "", err
		}
		rname, _, err := readDNSName(msg, end1)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s %s", mname, rname), nil
	case 16: // TXT — length-prefixed character-strings
		var parts []string
		for i := 0; i < len(rdata); {
			l := int(rdata[i])
			i++
			if i+l > len(rdata) {
				return "", errors.New("bad TXT rdata")
			}
			parts = append(parts, string(rdata[i:i+l]))
			i += l
		}
		return strings.Join(parts, " "), nil
	default:
		return fmt.Sprintf("\\# %d %x", len(rdata), rdata), nil
	}
}

func dnsTypeName(t uint16) string {
	for name, v := range dnsRecordTypes {
		if v == t {
			return name
		}
	}
	switch t {
	case 1:
		return "A"
	case 28:
		return "AAAA"
	}
	return fmt.Sprintf("TYPE%d", t)
}

type dnsErrorClassification struct {
	ErrorType   string
	ErrorCode   string
	ErrorStage  string
	ErrorDetail string
}

// classifyDNSErrorDetailed converts an exchange failure into stable metadata.
// The original wrapped error is retained verbatim for diagnostics.
func classifyDNSErrorDetailed(err error, stage string) dnsErrorClassification {
	if errors.Is(err, errDNSMalformed) {
		return dnsErrorClassification{
			ErrorType: "DNS_MALFORMED_RESPONSE", ErrorCode: "MALFORMED_RESPONSE",
			ErrorStage: "DNS_RESPONSE_PARSE", ErrorDetail: err.Error(),
		}
	}
	classification := dnsErrorClassification{ErrorStage: stage, ErrorDetail: err.Error()}
	switch {
	case strings.HasPrefix(err.Error(), "DNS_TIMEOUT:"):
		classification.ErrorType = "DNS_TIMEOUT"
		classification.ErrorCode = "TIMEOUT"
	case strings.HasPrefix(err.Error(), "DNS_NXDOMAIN:"):
		classification.ErrorType = "DNS_NXDOMAIN"
		classification.ErrorCode = "DNS_NXDOMAIN"
	case strings.HasPrefix(err.Error(), "CONNECTION_REFUSED:"):
		classification.ErrorType = "CONNECTION_REFUSED"
		classification.ErrorCode = "ECONNREFUSED"
	case strings.HasPrefix(err.Error(), "NETWORK_UNREACHABLE:"):
		classification.ErrorType = "NETWORK_UNREACHABLE"
		classification.ErrorCode = "NETWORK_UNREACHABLE"
	case strings.HasPrefix(err.Error(), "NETWORK_ERROR:"):
		classification.ErrorType = "NETWORK_ERROR"
		classification.ErrorCode = "NETWORK_ERROR"
	default:
		classification.ErrorType = "DNS_ERROR"
		classification.ErrorCode = "DNS_ERROR"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ETIMEDOUT:
			classification.ErrorCode = "ETIMEDOUT"
		case syscall.ECONNREFUSED:
			classification.ErrorCode = "ECONNREFUSED"
		case syscall.EHOSTUNREACH:
			classification.ErrorCode = "EHOSTUNREACH"
		case syscall.ENETUNREACH:
			classification.ErrorCode = "ENETUNREACH"
		case syscall.ECONNRESET:
			classification.ErrorCode = "ECONNRESET"
		case syscall.EPIPE:
			classification.ErrorCode = "EPIPE"
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		classification.ErrorCode = "DEADLINE_EXCEEDED"
	}
	return classification
}

// classifyDNSError maps transport errors to stable prefixes stored in
// ErrorType/ErrorDetail. Timeouts, refusals and unreachable hosts stay
// distinct — a timeout is never reported as proof of blocking.
func classifyDNSError(err error) error {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.IsTimeout {
			return fmt.Errorf("DNS_TIMEOUT: %w", err)
		}
		if dnsErr.IsNotFound {
			return fmt.Errorf("DNS_NXDOMAIN: %w", err)
		}
		return fmt.Errorf("DNS_ERROR: %w", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("DNS_TIMEOUT: %w", err)
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		switch {
		case errors.Is(opErr.Err, syscall.ECONNREFUSED):
			return fmt.Errorf("CONNECTION_REFUSED: %w", err)
		case errors.Is(opErr.Err, syscall.ENETUNREACH), errors.Is(opErr.Err, syscall.EHOSTUNREACH):
			return fmt.Errorf("NETWORK_UNREACHABLE: %w", err)
		case errors.Is(opErr.Err, os.ErrDeadlineExceeded), isTimeoutErr(opErr.Err):
			return fmt.Errorf("DNS_TIMEOUT: %w", err)
		}
		return fmt.Errorf("NETWORK_ERROR: %w", err)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) || isTimeoutErr(err) {
		return fmt.Errorf("DNS_TIMEOUT: %w", err)
	}
	return fmt.Errorf("DNS_ERROR: %w", err)
}

func isTimeoutErr(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
