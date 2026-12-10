package validate

import (
	"errors"
	"strings"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestProbeSpec(t *testing.T) {
	spec := func(kind, target string) *ovpv1.ProbeSpec {
		return &ovpv1.ProbeSpec{Id: 3, Kind: kind, Target: target, IntervalSec: 60, TimeoutSec: 10}
	}
	with := func(p *ovpv1.ProbeSpec, mutate func(p *ovpv1.ProbeSpec)) *ovpv1.ProbeSpec {
		mutate(p)
		return p
	}
	tests := []struct {
		name string
		p    *ovpv1.ProbeSpec
		ok   bool
	}{
		{"http", spec("http", "http://127.0.0.1:8080/health"), true},
		{"https", spec("http", "https://example.com/"), true},
		{"http ipv6", spec("http", "http://[::1]:8080/"), true},
		{"http without scheme", spec("http", "example.com/health"), false},
		{"http with other scheme", spec("http", "ftp://example.com/"), false},
		{"http without host", spec("http", "http:///health"), false},
		{"http unparsable", spec("http", "http://exa mple.com/%zz"), false},

		{"tcp", spec("tcp", "192.168.1.1:22"), true},
		{"tcp hostname", spec("tcp", "db.internal:5432"), true},
		{"tcp ipv6", spec("tcp", "[::1]:6379"), true},
		{"tcp without port", spec("tcp", "192.168.1.1"), false},
		{"tcp without host", spec("tcp", ":22"), false},
		{"tcp port zero", spec("tcp", "host:0"), false},
		{"tcp port too large", spec("tcp", "host:65536"), false},
		{"tcp port name", spec("tcp", "host:ssh"), false},

		{"process", spec("process", "nginx"), true},
		{"process with extension", spec("process", "nginx.exe"), true},
		{"process with unix path", spec("process", "/usr/sbin/nginx"), false},
		{"process with windows path", spec("process", `C:\nginx\nginx.exe`), false},
		{"process name too long", spec("process", strings.Repeat("n", 256)), false},

		{"unknown kind", spec("icmp", "192.168.1.1"), false},
		{"empty kind", spec("", "192.168.1.1:22"), false},
		{"empty target", spec("tcp", ""), false},
		{"target of control characters only", spec("tcp", "\n\t"), false},

		{"interval min", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.IntervalSec = 10 }), true},
		{"interval max", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.IntervalSec = 3600 }), true},
		{"interval too small", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.IntervalSec = 9 }), false},
		{"interval too large", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.IntervalSec = 3601 }), false},
		{"interval zero", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.IntervalSec = 0 }), false},
		{"timeout min", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.TimeoutSec = 1 }), true},
		{"timeout max", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.TimeoutSec = 30 }), true},
		{"timeout zero", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.TimeoutSec = 0 }), false},
		{"timeout too large", with(spec("tcp", "h:1"), func(p *ovpv1.ProbeSpec) { p.TimeoutSec = 31 }), false},

		{"status default", with(spec("http", "http://h/"), func(p *ovpv1.ProbeSpec) { p.ExpectStatus = 0 }), true},
		{"status 204", with(spec("http", "http://h/"), func(p *ovpv1.ProbeSpec) { p.ExpectStatus = 204 }), true},
		{"status 599", with(spec("http", "http://h/"), func(p *ovpv1.ProbeSpec) { p.ExpectStatus = 599 }), true},
		{"status 99", with(spec("http", "http://h/"), func(p *ovpv1.ProbeSpec) { p.ExpectStatus = 99 }), false},
		{"status 600", with(spec("http", "http://h/"), func(p *ovpv1.ProbeSpec) { p.ExpectStatus = 600 }), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ProbeSpec(tt.p)
			if (err == nil) != tt.ok {
				t.Fatalf("ProbeSpec() error = %v, want ok = %v", err, tt.ok)
			}
			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("ProbeSpec() error = %v, want it to wrap ErrInvalid", err)
			}
		})
	}
	if err := ProbeSpec(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("ProbeSpec(nil) error = %v, want ErrInvalid", err)
	}
}

func TestProbeSpecCleansInPlace(t *testing.T) {
	p := &ovpv1.ProbeSpec{
		Id:          3,
		Kind:        "http\n",
		Target:      "https://example.com/\thealth",
		IntervalSec: 60,
		TimeoutSec:  10,
		Expect:      "ok\r\n" + strings.Repeat("e", 300),
	}
	if err := ProbeSpec(p); err != nil {
		t.Fatalf("ProbeSpec() error = %v", err)
	}
	if p.Kind != "http" {
		t.Errorf("Kind = %q, want http", p.Kind)
	}
	if p.Target != "https://example.com/health" {
		t.Errorf("Target = %q, want https://example.com/health", p.Target)
	}
	if want := "ok" + strings.Repeat("e", 254); p.Expect != want {
		t.Errorf("Expect len = %d, want 256 without control characters", len(p.Expect))
	}
	if p.Id != 3 {
		t.Errorf("Id = %d, want 3", p.Id)
	}
}

func TestProbeLimits(t *testing.T) {
	if MinProbeIntervalSec != 10 || MaxProbeIntervalSec != 3600 || MinProbeTimeoutSec != 1 || MaxProbeTimeoutSec != 30 {
		t.Errorf("probe limits = %d-%d, %d-%d; want 10-3600, 1-30",
			MinProbeIntervalSec, MaxProbeIntervalSec, MinProbeTimeoutSec, MaxProbeTimeoutSec)
	}
}
