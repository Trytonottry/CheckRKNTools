package main

import (
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"ip_checker/pkg/models"
)

func TestObservationsCountAsAnomalies(t *testing.T) {
	for name, dpi := range map[string]models.DPIAnalysis{
		"client diff": {TLSClientBehaviorDiff: true},
		"SNI diff":    {SNIBehaviorDiff: true},
		"all failed":  {AllHandshakesFailed: true},
	} {
		if !isAnomaly(models.ProbeResult{IsAlive: true, DPI: dpi}) {
			t.Errorf("%s is not reported as an anomaly", name)
		}
	}
	if isAnomaly(models.ProbeResult{IsAlive: true}) {
		t.Error("clean result reported as an anomaly")
	}
}

func TestIPStoreRejectsNonPublicAddresses(t *testing.T) {
	store := NewIPStore(filepath.Join(t.TempDir(), "ips.txt"), 10)
	added, _, errs, err := store.Add([]string{"192.168.1.1", "127.0.0.1", "1.1.1.1"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0] != "1.1.1.1" || len(errs) != 2 {
		t.Fatalf("added=%v errs=%v", added, errs)
	}
}

func TestRedactRemovesToken(t *testing.T) {
	tg := NewTelegram("secret-token")
	err := tg.redact(&url.Error{Op: "Post", URL: tg.base + "/botsecret-token/getUpdates", Err: errors.New("timeout")})
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("token leaked: %v", err)
	}
}
