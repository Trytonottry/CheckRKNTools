package main

import (
	"strconv"
	"strings"
	"time"
)

// runConfigSchema is the layout version of the report's metadata.config map.
const runConfigSchema = "1"

// probeKindTCPTLS names what this binary measures. It matches
// models.ProbeKindTCPTLS; the checker does not import the server's models.
const probeKindTCPTLS = "tcp_tls"

// runSettings is everything that shapes a run, gathered in one place so the
// report can state exactly how its numbers were produced.
type runSettings struct {
	probe           probeConfig
	workers         int
	ports           []int
	speedURL        string
	speedControlURL string
	speedBytes      int64
	speedTimeout    time.Duration
}

// buildRunConfig describes the effective configuration of a run as a flat
// string map (see docs/OBSERVATIONS.md). Only settings that influenced the run
// are included: the control domain, for example, is meaningless without DPI.
func buildRunConfig(s runSettings) map[string]string {
	repeatMaxAttempts := s.probe.repeatMaxAttempts
	if repeatMaxAttempts < 1 {
		repeatMaxAttempts = 1
	}
	c := map[string]string{
		// Written by earlier versions; kept unchanged for existing readers.
		"timeout":      s.probe.timeout.String(),
		"workers":      strconv.Itoa(s.workers),
		"throttle":     strconv.FormatBool(s.probe.testThrottle),
		"dpi":          strconv.FormatBool(s.probe.testDPI),
		"targetDomain": s.probe.targetDomain,

		"config_schema":       runConfigSchema,
		"methodology_version": methodologyVersion,
		"probe":               probeKindTCPTLS,
		"repeat_max_attempts": strconv.Itoa(repeatMaxAttempts),
		"rdns":                strconv.FormatBool(s.probe.doRDNS),
		"whois":               strconv.FormatBool(s.probe.doWhois),
	}
	if repeatMaxAttempts > 1 {
		c["repeat_interval"] = s.probe.repeatInterval.String()
		c["repeat_rate_limit"] = s.probe.repeatRateLimit.String()
	}
	if len(s.ports) > 0 {
		parts := make([]string, len(s.ports))
		for i, port := range s.ports {
			parts[i] = strconv.Itoa(port)
		}
		c["ports"] = strings.Join(parts, ",")
	}
	if s.probe.testDPI {
		c["control_domain"] = s.probe.controlDomain
	}
	if s.probe.testThrottle {
		c["throttle_samples"] = strconv.Itoa(s.probe.throttleSamples)
		c["throttle_interval"] = s.probe.throttleInterval.String()
	}
	if s.speedURL != "" && s.speedControlURL != "" {
		c["speed_url"] = s.speedURL
		c["speed_control_url"] = s.speedControlURL
		c["speed_bytes"] = strconv.FormatInt(s.speedBytes, 10)
		c["speed_timeout"] = s.speedTimeout.String()
	}
	return c
}
