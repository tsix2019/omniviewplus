package ovpv1

import (
	"testing"
	"time"
)

func TestProtocolConstants(t *testing.T) {
	if Subprotocol != "ovp.v1" {
		t.Errorf("Subprotocol = %q, want ovp.v1", Subprotocol)
	}
	if ProtocolVersion != 1 {
		t.Errorf("ProtocolVersion = %d, want 1", ProtocolVersion)
	}
	// The untyped constant must be assignable to the Hello field.
	if h := (&Hello{Protocol: ProtocolVersion}); h.GetProtocol() != 1 {
		t.Errorf("Hello.Protocol = %d, want 1", h.GetProtocol())
	}

	codes := []struct {
		name string
		got  int
		want int
	}{
		{"CloseProtocol", CloseProtocol, 4001},
		{"CloseBadToken", CloseBadToken, 4003},
		{"CloseReplaced", CloseReplaced, 4008},
		{"CloseRateLimited", CloseRateLimited, 4029},
	}
	for _, c := range codes {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}

	if PingInterval != 25*time.Second {
		t.Errorf("PingInterval = %v, want 25s", PingInterval)
	}
	if PingTimeout != 10*time.Second {
		t.Errorf("PingTimeout = %v, want 10s", PingTimeout)
	}
	if HeaderEnroll != "X-OVP-Enroll" {
		t.Errorf("HeaderEnroll = %q, want X-OVP-Enroll", HeaderEnroll)
	}
	if HeaderFingerprint != "X-OVP-Fingerprint" {
		t.Errorf("HeaderFingerprint = %q, want X-OVP-Fingerprint", HeaderFingerprint)
	}
}
