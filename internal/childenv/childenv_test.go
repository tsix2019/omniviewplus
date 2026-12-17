package childenv

import (
	"reflect"
	"testing"
)

func TestScrubDropsOVPVariables(t *testing.T) {
	in := []string{"PATH=/usr/bin", "OVP_TOKEN=secret", "ovp_enroll_token=secret2", "Ovp_Hub=https://h", "OVPX=kept", "HOME=/root"}
	want := []string{"PATH=/usr/bin", "OVPX=kept", "HOME=/root"}
	if got := Scrub(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("Scrub = %q, want %q", got, want)
	}
	if got := Scrub(nil); len(got) != 0 {
		t.Fatalf("Scrub(nil) = %q", got)
	}
}
