package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReadJobTargetsSupportsPerTargetPortsAndComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "targets.txt")
	content := "# comment\n8.8.8.8\n104.20.42.91 80 # per-target port\n[2606:4700:4700::1111]:8443\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readJobTargets(path, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"8.8.8.8", "104.20.42.91 80", "2606:4700:4700::1111 8443"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %#v, want %#v", got, want)
	}
}

func TestProfileSpecMapsFlags(t *testing.T) {
	quick := profileSpec("quick", []string{"8.8.8.8"}, []int{443}, "youtube.com", "3s", 10, "5m")
	if err := quick.Validate(); err != nil {
		t.Fatal(err)
	}
	if quick.DoDPI || quick.DoThrottle || quick.DoRDNS || quick.DoWhois {
		t.Fatalf("quick profile unexpectedly enables extra checks: %+v", quick)
	}
	standard := profileSpec("standard", []string{"8.8.8.8"}, []int{443}, "youtube.com", "3s", 10, "5m")
	if err := standard.Validate(); err != nil {
		t.Fatal(err)
	}
	if !standard.DoDPI || standard.DoThrottle || standard.DoWhois {
		t.Fatalf("unexpected standard profile: %+v", standard)
	}
	full := profileSpec("full", []string{"8.8.8.8"}, []int{443}, "youtube.com", "3s", 10, "5m")
	if err := full.Validate(); err != nil {
		t.Fatal(err)
	}
	if !full.DoDPI || !full.DoThrottle || !full.DoRDNS || !full.DoWhois {
		t.Fatalf("unexpected full profile: %+v", full)
	}
}

func TestScanJobSpecPerTargetPortOverridesGlobalPorts(t *testing.T) {
	spec := profileSpec("quick", []string{"104.20.42.91 80", "8.8.8.8"}, []int{443}, "", "3s", 10, "5m")
	if err := spec.Validate(); err != nil {
		t.Fatalf("per-target port spec rejected: %v", err)
	}
	if spec.Targets[0] != "104.20.42.91 80" {
		t.Fatalf("target with explicit port changed unexpectedly: %q", spec.Targets[0])
	}
}
