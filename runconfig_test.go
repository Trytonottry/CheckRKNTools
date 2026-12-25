package main

import (
	"testing"
	"time"
)

func TestBuildRunConfigKeepsLegacyKeysAndFormats(t *testing.T) {
	got := buildRunConfig(runSettings{
		probe: probeConfig{
			timeout: 3 * time.Second, testDPI: true, targetDomain: "example.org",
			controlDomain: "example.com", doRDNS: true,
			repeatMaxAttempts: 2, repeatInterval: 500 * time.Millisecond, repeatRateLimit: 20 * time.Millisecond,
		},
		workers: 20, ports: []int{443, 8443},
	})
	for key, want := range map[string]string{
		"timeout": "3s", "workers": "20", "throttle": "false", "dpi": "true", "targetDomain": "example.org",
	} {
		if got[key] != want {
			t.Errorf("legacy key %s = %q, want %q", key, got[key], want)
		}
	}
	for key, want := range map[string]string{
		"config_schema": runConfigSchema, "methodology_version": methodologyVersion, "probe": "tcp_tls",
		"rdns": "true", "whois": "false", "ports": "443,8443", "control_domain": "example.com",
		"repeat_max_attempts": "2", "repeat_interval": "500ms", "repeat_rate_limit": "20ms",
	} {
		if got[key] != want {
			t.Errorf("key %s = %q, want %q", key, got[key], want)
		}
	}
}

func TestBuildRunConfigOmitsSettingsThatDidNotApply(t *testing.T) {
	got := buildRunConfig(runSettings{probe: probeConfig{timeout: time.Second, controlDomain: "example.com", throttleSamples: 5}, workers: 1})
	for _, key := range []string{"control_domain", "throttle_samples", "throttle_interval", "speed_url", "speed_control_url", "ports", "repeat_interval", "repeat_rate_limit"} {
		if _, present := got[key]; present {
			t.Errorf("%s must be absent when its feature is off", key)
		}
	}
}

func TestBuildRunConfigRecordsThrottleAndSpeedSettings(t *testing.T) {
	got := buildRunConfig(runSettings{
		probe:    probeConfig{timeout: time.Second, testThrottle: true, throttleSamples: 5, throttleInterval: 50 * time.Millisecond},
		workers:  4,
		speedURL: "https://a.example/f", speedControlURL: "https://b.example/f", speedBytes: 2 << 20, speedTimeout: 15 * time.Second,
	})
	for key, want := range map[string]string{
		"throttle": "true", "throttle_samples": "5", "throttle_interval": "50ms",
		"speed_url": "https://a.example/f", "speed_control_url": "https://b.example/f", "speed_bytes": "2097152", "speed_timeout": "15s",
	} {
		if got[key] != want {
			t.Errorf("key %s = %q, want %q", key, got[key], want)
		}
	}
}
