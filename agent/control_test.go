package main

import (
	"net"
	"testing"
)

func TestSelectControlIPsKeepsOneAddressPerFamily(t *testing.T) {
	addresses := []net.IPAddr{
		{IP: net.ParseIP("192.168.1.1")},
		{IP: net.ParseIP("8.8.8.8")},
		{IP: net.ParseIP("1.1.1.1")},
		{IP: net.ParseIP("2001:4860:4860::8888")},
		{IP: net.ParseIP("fe80::1")},
	}
	got := selectControlIPs(addresses)
	if len(got) != 2 {
		t.Fatalf("selected %d addresses, want one per family: %v", len(got), got)
	}
	if got[0].String() != "8.8.8.8" || got[1].String() != "2001:4860:4860::8888" {
		t.Fatalf("unexpected selected addresses: %v", got)
	}
}

func TestControlCheckStatus(t *testing.T) {
	tests := []struct {
		configured, healthy int
		want                string
	}{
		{3, 3, "healthy"},
		{3, 1, "degraded"},
		{3, 0, "unavailable"},
		{1, 0, "unavailable"},
	}
	for _, test := range tests {
		if got := controlCheckStatus(test.configured, test.healthy); got != test.want {
			t.Errorf("controlCheckStatus(%d,%d) = %q, want %q", test.configured, test.healthy, got, test.want)
		}
	}
}

func TestValidControlHostname(t *testing.T) {
	for _, hostname := range []string{"www.cloudflare.com", "example.test", "a-b.example.org"} {
		if !validControlHostname(hostname) {
			t.Errorf("hostname %q rejected", hostname)
		}
	}
	for _, hostname := range []string{"", "https://example.com", "example.com:443", "127.0.0.1", "bad host", "-bad.example"} {
		if validControlHostname(hostname) {
			t.Errorf("hostname %q accepted", hostname)
		}
	}
}
