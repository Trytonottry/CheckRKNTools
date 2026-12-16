package db

import (
	"testing"

	"ip_checker/pkg/models"
)

func TestAgentSupportedKindsDefaultsToTCPTLS(t *testing.T) {
	for _, raw := range [][]byte{nil, {}, []byte("null"), []byte("[]"), []byte(`"bad"`)} {
		kinds := agentSupportedKinds(raw)
		if len(kinds) != 1 || kinds[0] != models.ProbeKindTCPTLS {
			t.Fatalf("capabilities %s -> %v, want [tcp_tls]", raw, kinds)
		}
	}
}

func TestAgentSupportedKindsFiltersAndDedupes(t *testing.T) {
	kinds := agentSupportedKinds([]byte(`["tcp_tls","TCP_TLS","dns","bogus","http"]`))
	// dns/http/bogus are unknown to this build and dropped; tcp_tls deduped.
	if len(kinds) != 1 || kinds[0] != models.ProbeKindTCPTLS {
		t.Fatalf("kinds = %v, want [tcp_tls]", kinds)
	}
}
