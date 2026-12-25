package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"ip_checker/pkg/models"
)

const (
	controlStageTimeout = 3 * time.Second
	controlResolverName = "system"
)

func runControlChecks(ctx context.Context, endpoints []string) *models.ControlCheckReport {
	if len(endpoints) == 0 {
		return nil
	}
	report := &models.ControlCheckReport{
		ObservedAt: time.Now().UTC(), ConfiguredEndpoints: len(endpoints),
		Observations: make([]models.ControlObservation, 0, len(endpoints)*2),
	}
	// The configuration validator caps this fan-out at five endpoints. Running
	// them concurrently keeps the total control-check duration bounded by one
	// endpoint's DNS/TCP/TLS timeout budget instead of multiplying it by N.
	results := make([][]models.ControlObservation, len(endpoints))
	var wg sync.WaitGroup
	for i, endpoint := range endpoints {
		wg.Add(1)
		go func(index int, hostname string) {
			defer wg.Done()
			results[index] = measureControlEndpoint(ctx, hostname)
		}(i, endpoint)
	}
	wg.Wait()
	for _, observations := range results {
		report.Observations = append(report.Observations, observations...)
		healthy := false
		for _, observation := range observations {
			healthy = healthy || observation.TLSSuccess
		}
		if healthy {
			report.HealthyEndpoints++
		}
	}
	report.Status = controlCheckStatus(report.ConfiguredEndpoints, report.HealthyEndpoints)
	return report
}

func controlCheckStatus(configured, healthy int) string {
	if configured > 0 && healthy == configured {
		return "healthy"
	}
	if healthy > 0 {
		return "degraded"
	}
	return "unavailable"
}

func measureControlEndpoint(parent context.Context, hostname string) []models.ControlObservation {
	observedAt := time.Now().UTC()
	dnsCtx, cancel := context.WithTimeout(parent, controlStageTimeout)
	started := time.Now()
	addresses, err := net.DefaultResolver.LookupIPAddr(dnsCtx, hostname)
	dnsDuration := float64(time.Since(started)) / float64(time.Millisecond)
	cancel()

	if err != nil {
		code, detail := controlError(err)
		return []models.ControlObservation{{
			Endpoint: hostname, Hostname: hostname, AddressFamily: "unknown",
			Resolver: controlResolverName, ObservedAt: observedAt,
			DNSDurationMs: dnsDuration, DNSErrorType: "DNS_ERROR", DNSErrorCode: code, DNSErrorDetail: detail,
		}}
	}

	selected := selectControlIPs(addresses)
	if len(selected) == 0 {
		return []models.ControlObservation{{
			Endpoint: hostname, Hostname: hostname, AddressFamily: "unknown",
			Resolver: controlResolverName, ObservedAt: observedAt, DNSSuccess: false,
			DNSDurationMs: dnsDuration,
			DNSErrorType:  "DNS_ERROR", DNSErrorCode: "NO_PUBLIC_ADDRESS",
			DNSErrorDetail: "resolver returned no usable unicast addresses",
		}}
	}

	observations := make([]models.ControlObservation, 0, len(selected))
	for _, ip := range selected {
		observation := models.ControlObservation{
			Endpoint: hostname, Hostname: hostname, Address: ip.String(),
			AddressFamily: "ipv4", Resolver: controlResolverName,
			ObservedAt: observedAt, DNSSuccess: true, DNSDurationMs: dnsDuration,
		}
		if ip.To4() == nil {
			observation.AddressFamily = "ipv6"
		}
		measureControlAddress(parent, &observation)
		observations = append(observations, observation)
	}
	return observations
}

func selectControlIPs(addresses []net.IPAddr) []net.IP {
	var ipv4, ipv6 net.IP
	for _, entry := range addresses {
		ip := entry.IP
		if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
			ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			continue
		}
		if ip.To4() != nil {
			if ipv4 == nil {
				ipv4 = append(net.IP(nil), ip.To4()...)
			}
		} else if ipv6 == nil {
			ipv6 = append(net.IP(nil), ip...)
		}
	}
	selected := make([]net.IP, 0, 2)
	if ipv4 != nil {
		selected = append(selected, ipv4)
	}
	if ipv6 != nil {
		selected = append(selected, ipv6)
	}
	return selected
}

func measureControlAddress(parent context.Context, observation *models.ControlObservation) {
	dialCtx, cancel := context.WithTimeout(parent, controlStageTimeout)
	defer cancel()
	started := time.Now()
	conn, err := (&net.Dialer{}).DialContext(dialCtx, "tcp", net.JoinHostPort(observation.Address, "443"))
	observation.TCPConnectMs = float64(time.Since(started)) / float64(time.Millisecond)
	if err != nil {
		code, detail := controlError(err)
		observation.TCPErrorType, observation.TCPErrorCode, observation.TCPErrorDetail = "TCP_ERROR", code, detail
		observation.TLSErrorType, observation.TLSErrorCode, observation.TLSErrorDetail = "TLS_ERROR", code, detail
		observation.TLSErrorStage = "TLS_CONNECT"
		return
	}
	observation.TCPSuccess = true
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{ServerName: observation.Hostname, MinVersion: tls.VersionTLS12})
	_ = tlsConn.SetDeadline(time.Now().Add(controlStageTimeout))
	started = time.Now()
	tlsCtx, tlsCancel := context.WithTimeout(parent, controlStageTimeout)
	err = tlsConn.HandshakeContext(tlsCtx)
	tlsCancel()
	observation.TLSHandshakeMs = float64(time.Since(started)) / float64(time.Millisecond)
	if err != nil {
		code, detail := controlError(err)
		observation.TLSErrorType, observation.TLSErrorCode, observation.TLSErrorDetail = "TLS_ERROR", code, detail
		observation.TLSErrorStage = "TLS_HANDSHAKE"
		return
	}
	state := tlsConn.ConnectionState()
	observation.TLSSuccess = true
	observation.TLSVersion = tls.VersionName(state.Version)
	observation.TLSCipherSuite = tls.CipherSuiteName(state.CipherSuite)
	observation.TLSALPN = state.NegotiatedProtocol
}

func controlError(err error) (string, string) {
	code := "OTHER"
	var networkError net.Error
	switch {
	case errors.As(err, &networkError) && networkError.Timeout():
		code = "TIMEOUT"
	case errors.Is(err, syscall.ECONNREFUSED):
		code = "CONNECTION_REFUSED"
	case errors.Is(err, syscall.ENETUNREACH):
		code = "NET_UNREACH"
	case errors.Is(err, syscall.EHOSTUNREACH):
		code = "HOST_UNREACH"
	case errors.Is(err, context.DeadlineExceeded):
		code = "TIMEOUT"
	case errors.Is(err, context.Canceled):
		code = "CANCELLED"
	}
	detail := strings.TrimSpace(err.Error())
	if len(detail) > 512 {
		detail = detail[:512]
	}
	return code, detail
}
