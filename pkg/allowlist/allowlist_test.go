package allowlist

import (
	"testing"
)

func allow(k, v string) Rule    { return Rule{Kind: k, Value: v, Action: "allow", Active: true} }
func deny(k, v string) Rule     { return Rule{Kind: k, Value: v, Action: "deny", Active: true} }
func inactive(k, v string) Rule { return Rule{Kind: k, Value: v, Action: "allow", Active: false} }

func TestNormalizeRule(t *testing.T) {
	cases := []struct {
		kind, in, want string
		wantErr        bool
	}{
		{"ip", "203.0.113.10", "203.0.113.10", false},
		{"ip", "::ffff:203.0.113.10", "203.0.113.10", false}, // canonicalized
		{"ip", "not-an-ip", "", true},
		{"cidr", "203.0.113.0/24", "203.0.113.0/24", false},
		{"cidr", "203.0.113.5/24", "203.0.113.0/24", false}, // canonical network
		{"cidr", "bad", "", true},
		{"domain", "Example.COM.", "example.com", false},
		{"domain", "bad domain!", "", true},
		{"domain", "a..b", "", true},
		{"domain", "-lead.com", "-lead.com", false}, // hyphen ok at this layer
		{"other", "x", "", true},
	}
	for _, c := range cases {
		got, err := NormalizeRule(c.kind, c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("%s %q: expected error", c.kind, c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s %q: %v", c.kind, c.in, err)
		}
		if got != c.want {
			t.Fatalf("%s %q: got %q want %q", c.kind, c.in, got, c.want)
		}
	}
}

func TestCheckIPAllowDenyCidr(t *testing.T) {
	rules := []Rule{allow("cidr", "203.0.113.0/24"), deny("ip", "203.0.113.10")}
	if r := CheckIP("203.0.113.5", rules); !r.Allowed {
		t.Fatalf("expected allow inside cidr: %s", r.Reason)
	}
	if r := CheckIP("203.0.113.10", rules); r.Allowed {
		t.Fatal("deny must beat cidr allow")
	}
	if r := CheckIP("198.51.100.1", rules); r.Allowed {
		t.Fatal("outside cidr must be denied")
	}
	// IPv6 rules
	v6 := []Rule{allow("cidr", "2001:db8::/32")}
	if r := CheckIP("2001:db8::1", v6); !r.Allowed {
		t.Fatalf("v6 cidr: %s", r.Reason)
	}
	if r := CheckIP("2001:db9::1", v6); r.Allowed {
		t.Fatal("outside v6 cidr must be denied")
	}
}

func TestCheckIPCanonicalizationBypass(t *testing.T) {
	// IPv4-mapped IPv6 and alternate spellings must not bypass an ip deny.
	rules := []Rule{deny("ip", "203.0.113.10")}
	for _, spoof := range []string{"203.0.113.10", "::ffff:203.0.113.10", "::ffff:cb00:710a"} {
		if r := CheckIP(spoof, rules); r.Allowed {
			t.Fatalf("bypass via %q", spoof)
		}
	}
}

func TestCheckDomain(t *testing.T) {
	rules := []Rule{allow("domain", "example.com")}
	if r := Check("example.com", rules); !r.Allowed {
		t.Fatal("exact domain")
	}
	if r := Check("www.example.com", rules); !r.Allowed {
		t.Fatal("subdomain should match")
	}
	if r := Check("notexample.com", rules); r.Allowed {
		t.Fatal("suffix without dot must not match")
	}
	if r := Check("example.com.evil.org", rules); r.Allowed {
		t.Fatal("domain as prefix must not match")
	}
	// deny wins
	rules = append(rules, deny("domain", "www.example.com"))
	if r := Check("www.example.com", rules); r.Allowed {
		t.Fatal("domain deny must win")
	}
	// inactive rules ignored
	rules = []Rule{inactive("domain", "example.com")}
	if r := Check("example.com", rules); r.Allowed {
		t.Fatal("inactive rule must not allow")
	}
}

func TestDefaultDeny(t *testing.T) {
	if r := Check("8.8.8.8", nil); r.Allowed {
		t.Fatal("empty ruleset must deny")
	}
	if r := Check("anything.example", nil); r.Allowed {
		t.Fatal("empty ruleset must deny domains")
	}
	if r := Check("", nil); r.Allowed {
		t.Fatal("empty target must deny")
	}
}

func TestCheckTargetRouting(t *testing.T) {
	rules := []Rule{allow("ip", "203.0.113.10"), allow("domain", "example.com")}
	if r := Check("203.0.113.10", rules); !r.Allowed {
		t.Fatal("ip target")
	}
	if r := Check("203.0.113.11", rules); r.Allowed {
		t.Fatal("unlisted ip denied")
	}
	if r := Check("sub.example.com", rules); !r.Allowed {
		t.Fatal("domain target")
	}
	// domain rules must NOT allow bare IPs and vice versa
	if r := Check("example.com", []Rule{allow("ip", "203.0.113.10")}); r.Allowed {
		t.Fatal("ip rule must not allow domain")
	}
}

func TestTrailingDotAndCase(t *testing.T) {
	rules := []Rule{allow("domain", "example.com")}
	if r := Check("WWW.EXAMPLE.COM.", rules); !r.Allowed {
		t.Fatal("case/trailing-dot normalization")
	}
}
