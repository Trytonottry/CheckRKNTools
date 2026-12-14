package db

import "testing"

func TestParseASNOrg(t *testing.T) {
	tests := []struct {
		input string
		asn   uint64
		org   string
	}{
		{input: "AS15169 Google LLC", asn: 15169, org: "Google LLC"},
		{input: "AS13335 Cloudflare, Inc.", asn: 13335, org: "Cloudflare, Inc."},
		{input: "AS12345", asn: 12345, org: ""},
		{input: "Example ISP", asn: 0, org: ""},
		{input: "ASnotanumber Provider", asn: 0, org: ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			asn, org := parseASNOrg(tt.input)
			if asn != tt.asn || org != tt.org {
				t.Fatalf("parseASNOrg(%q) = (%d, %q), want (%d, %q)", tt.input, asn, org, tt.asn, tt.org)
			}
		})
	}
}
