package probe

import (
	"net/netip"
	"testing"
)

func mustAllow(t *testing.T, spec string) Allowlist {
	t.Helper()
	a, err := ParseAllowlist(spec)
	if err != nil {
		t.Fatalf("ParseAllowlist(%q): %v", spec, err)
	}
	return a
}

func TestParseAllowlistErrors(t *testing.T) {
	for _, spec := range []string{"", " , ", "none,local", "bad host!", "10.0.0.0/33", "::ffff:10.0.0.0/64"} {
		if _, err := ParseAllowlist(spec); err == nil {
			t.Errorf("ParseAllowlist(%q) should fail", spec)
		}
	}
}

func TestAllowed(t *testing.T) {
	cases := []struct {
		spec, kind, target string
		want               bool
	}{
		{"local", KindTCP, "127.0.0.1", true},
		{"local", KindTCP, "::1", true},
		{"local", KindTCP, "10.1.2.3", true},
		{"local", KindTCP, "172.16.0.1", true},
		{"local", KindTCP, "192.168.1.1", true},
		{"local", KindTCP, "fd00::1", true},
		{"local", KindTCP, "fe80::1", true},
		{"local", KindTCP, "fe80::1%eth0", true},
		{"local", KindTCP, "169.254.1.1", false},
		{"local", KindTCP, "::ffff:10.0.0.1", true},
		{"local", KindTCP, "8.8.8.8", false},
		{"local", KindTCP, "::ffff:8.8.8.8", false},
		{"local", KindHTTP, "2001:db8::1", false},
		{"local", KindHTTP, "example.com", false},
		{"local", KindHTTP, "localhost", false}, // decided after DNS resolution, not by name
		{"local", KindHTTP, "169.254.169.254", false},
		{"local", KindHTTP, "::ffff:169.254.169.254", false},
		{"local", KindHTTP, "fd00:ec2::254", false},
		{"local", KindHTTP, "169.254.1.1", false},
		{"local", KindHTTP, "169.254.0.23", false},
		{"local", KindHTTP, "169.254.170.2", false},
		{"local", KindHTTP, "::ffff:169.254.0.23", false},
		{"local", KindHTTP, "fd00:ec2::23", false},
		{"local", KindHTTP, "fd12:3456::1", true},
		{"local", KindHTTP, "10.0.0.1", true},
		{"169.254.0.0/16", KindHTTP, "169.254.1.1", true},
		{"fd00:ec2::254", KindHTTP, "fd00:ec2::254", true},
		{"local", KindHTTP, "fe80::1", true},
		{"169.254.169.254", KindHTTP, "169.254.169.254", true},
		{"169.254.169.254/32", KindHTTP, "169.254.169.254", true},
		{"local,169.254.169.254", KindHTTP, "169.254.169.254", true},
		{"any", KindHTTP, "169.254.169.254", true},
		{"::ffff:10.0.0.0/104", KindTCP, "10.1.1.1", true},
		{"::ffff:10.0.0.0/104", KindTCP, "11.1.1.1", false},
		{"any", KindHTTP, "8.8.8.8", true},
		{"any", KindHTTP, "example.com", true},
		{"none", KindTCP, "127.0.0.1", false},
		{"none", KindHTTP, "example.com", false},
		{"none", KindProcess, "nginx", true},
		{"10.0.0.0/8,example.com,203.0.113.7", KindTCP, "10.2.3.4", true},
		{"10.0.0.0/8,example.com,203.0.113.7", KindTCP, "192.168.1.1", false},
		{"10.0.0.0/8,example.com,203.0.113.7", KindTCP, "203.0.113.7", true},
		{"10.0.0.0/8,example.com,203.0.113.7", KindTCP, "203.0.113.8", false},
		{"10.0.0.0/8,example.com,203.0.113.7", KindHTTP, "example.com", true},
		{"10.0.0.0/8,example.com,203.0.113.7", KindHTTP, "EXAMPLE.com.", true},
		{"10.0.0.0/8,example.com,203.0.113.7", KindHTTP, "sub.example.com", false},
		{"local, Example.COM", KindHTTP, "example.com", true},
		{"local, Example.COM", KindHTTP, "192.168.0.9", true},
		{"local, Example.COM", KindHTTP, "9.9.9.9", false},
	}
	for _, tc := range cases {
		if got := mustAllow(t, tc.spec).Allowed(tc.kind, tc.target); got != tc.want {
			t.Errorf("%q.Allowed(%s, %s) = %v, want %v", tc.spec, tc.kind, tc.target, got, tc.want)
		}
	}
}

func TestCloudMetadata(t *testing.T) {
	for addr, want := range map[string]bool{
		"169.254.169.254":        true,
		"169.254.170.2":          true,
		"::ffff:169.254.169.254": true,
		"fd00:ec2::254":          true,
		"fd00:ec2::23%eth0":      true,
		"169.255.0.1":            false,
		"10.0.0.1":               false,
		"fe80::1":                false,
		"fd00:ec3::1":            false,
	} {
		if got := CloudMetadata(netip.MustParseAddr(addr)); got != want {
			t.Errorf("CloudMetadata(%s) = %v, want %v", addr, got, want)
		}
	}
}
