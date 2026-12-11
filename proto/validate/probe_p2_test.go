package validate

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func p2Spec(kind, target string, mutate ...func(p *ovpv1.ProbeSpec)) *ovpv1.ProbeSpec {
	p := &ovpv1.ProbeSpec{Id: 3, Kind: kind, Target: target, IntervalSec: 60, TimeoutSec: 10}
	for _, m := range mutate {
		m(p)
	}
	return p
}

func p2Steps(steps ...*ovpv1.HttpStep) func(p *ovpv1.ProbeSpec) {
	return func(p *ovpv1.ProbeSpec) { p.Steps = steps }
}

func TestProbeSpecNewKinds(t *testing.T) {
	okStep := &ovpv1.HttpStep{Method: "post", Url: "https://example.com/login", Extract: map[string]string{"token": "data.token"}}
	nine := make([]*ovpv1.HttpStep, 9)
	for i := range nine {
		nine[i] = &ovpv1.HttpStep{Url: "http://h/"}
	}
	// Each step stays under MaxProbeStepBody, together they exceed MaxMultistepBytes.
	half := strings.Repeat("b", MaxMultistepBytes/2)
	tests := []struct {
		name string
		p    *ovpv1.ProbeSpec
		ok   bool
	}{
		{"icmp ip", p2Spec("icmp", "192.168.1.1"), true},
		{"icmp hostname", p2Spec("icmp", "gw.lan", func(p *ovpv1.ProbeSpec) { p.Count = 10 }), true},
		{"icmp count too large", p2Spec("icmp", "gw.lan", func(p *ovpv1.ProbeSpec) { p.Count = 11 }), false},
		{"icmp target with port", p2Spec("icmp", "gw.lan:80"), false},
		{"icmp target with path", p2Spec("icmp", "gw.lan/x"), false},

		{"dns default type", p2Spec("dns", "example.com"), true},
		{"dns lower-case type", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsType = "txt" }), true},
		{"dns with server", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsType = "MX"; p.DnsServer = "192.168.1.1:5353" }), true},
		{"dns unknown type", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsType = "SRV" }), false},
		{"dns server without port", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "ns1.example.com" }), true},
		{"dns server v6", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "2001:db8::53" }), true},
		{"dns server [v6]:port", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "[2001:db8::53]:5353" }), true},
		{"dns server port 65535", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "192.0.2.1:65535" }), true},
		{"dns server port 0", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "192.0.2.1:0" }), false},
		{"dns server port too large", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "192.0.2.1:65536" }), false},
		{"dns server port not a number", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "192.0.2.1:dns" }), false},
		{"dns server signed port", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "192.0.2.1:+53" }), false},
		{"dns server empty port", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "192.0.2.1:" }), false},
		{"dns server empty host", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = ":53" }), false},
		{"dns server with path", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "ns/x" }), false},
		{"dns server bad colons", p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) { p.DnsServer = "a:b:c" }), false},

		{"tls", p2Spec("tls", "example.com:443", func(p *ovpv1.ProbeSpec) { p.MinDays = 30 }), true},
		{"tls without port", p2Spec("tls", "example.com"), false},
		{"tls min_days too large", p2Spec("tls", "example.com:443", func(p *ovpv1.ProbeSpec) { p.MinDays = 3651 }), false},

		{"container", p2Spec("container", "nginx-proxy"), true},
		{"container with slash", p2Spec("container", "a/b"), false},
		{"container with space", p2Spec("container", "a b"), false},
		{"container leading dot", p2Spec("container", ".hidden"), false},
		{"container name too long", p2Spec("container", strings.Repeat("c", 129)), false},

		{"http json", p2Spec("http", "http://h/api", func(p *ovpv1.ProbeSpec) { p.JsonPath = "status"; p.JsonExpect = "== ok" }), true},
		{"json_expect without json_path", p2Spec("http", "http://h/api", func(p *ovpv1.ProbeSpec) { p.JsonExpect = "== ok" }), false},

		{"multistep", p2Spec("multistep", "", p2Steps(okStep)), true},
		{"multistep variable in path and query", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/items/{{id}}?t={{ token }}"})), true},
		{"multistep variable as the whole url", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "{{base}}/health"})), false},
		{"multistep variable in scheme", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "{{s}}://h/"})), false},
		{"multistep variable in host", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://{{t}}.attacker.example/"})), false},
		{"multistep variable in port", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h:{{p}}/"})), false},
		{"multistep variable in userinfo", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://{{u}}@h/"})), false},
		{"multistep credentials in url", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://user:pw@h/"})), false},
		{"multistep with target", p2Spec("multistep", "x", p2Steps(okStep)), false},
		{"multistep without steps", p2Spec("multistep", ""), false},
		{"multistep nine steps", p2Spec("multistep", "", p2Steps(nine...)), false},
		{"multistep nil step", p2Spec("multistep", "", p2Steps(nil)), false},
		{"multistep bad method", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Method: "PATCH", Url: "http://h/"})), false},
		{"multistep bad url", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "ftp://h/"})), false},
		{"multistep bad status", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", ExpectStatus: 99})), false},
		{"multistep bad variable name", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Extract: map[string]string{"1x": "a"}})), false},
		{"multistep empty extract path", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Extract: map[string]string{"x": ""}})), false},
		{"multistep header authorization", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Headers: map[string]string{"Authorization": "Bearer x"}})), true},
		{"multistep header host", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Headers: map[string]string{"host": "other"}})), false},
		{"multistep header content-length", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Headers: map[string]string{"Content-Length": "5"}})), false},
		{"multistep header proxy", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Headers: map[string]string{"Proxy-Authorization": "x"}})), false},
		{"multistep header method override", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Headers: map[string]string{"X-HTTP-Method-Override": "DELETE"}})), false},
		{"multistep header with newline", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Headers: map[string]string{"X-A": "a\r\nX-B: b"}})), false},
		{"multistep body too large", p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Url: "http://h/", Body: strings.Repeat("b", MaxProbeStepBody+1)})), false},
		{"multistep steps too large together", p2Spec("multistep", "", p2Steps(
			&ovpv1.HttpStep{Method: "POST", Url: "http://h/", Body: half},
			&ovpv1.HttpStep{Method: "POST", Url: "http://h/", Body: half},
		)), false},

		{"unknown kind", p2Spec("domain", "example.com"), false},
		{"push is hub-only", p2Spec("push", ""), false},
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
}

// MaxMultistepBytes bounds the encoded size of a multistep probe: everything
// the steps carry is counted, so a probe the validator accepts adds at most
// a few KiB of protobuf framing to the limit inside a Config frame.
func TestAcceptedMultistepSizeIsBounded(t *testing.T) {
	steps := make([]*ovpv1.HttpStep, MaxProbeSteps)
	for i := range steps {
		st := &ovpv1.HttpStep{
			Method: "POST", Url: "http://h/" + strings.Repeat("u", 200),
			Expect: strings.Repeat("e", 256), JsonPath: "a", JsonExpect: "== " + strings.Repeat("j", 250),
			Headers: map[string]string{}, Extract: map[string]string{},
		}
		for h := 0; h < maxStepHeaders; h++ {
			st.Headers[fmt.Sprintf("X-H%02d", h)] = "v"
		}
		for x := 0; x < maxStepExtract; x++ {
			st.Extract[fmt.Sprintf("v%02d", x)] = "a.b"
		}
		steps[i] = st
	}
	p := p2Spec("multistep", "", p2Steps(steps...))
	room := MaxMultistepBytes - multistepBytes(p)
	if room <= 0 {
		t.Fatalf("test setup: steps already use %d bytes", multistepBytes(p))
	}
	steps[0].Body = strings.Repeat("b", min(room, MaxProbeStepBody))
	if err := ProbeSpec(p); err != nil {
		t.Fatalf("ProbeSpec() error = %v", err)
	}
	const framing = 16 << 10
	if n := proto.Size(p); n > MaxMultistepBytes+framing {
		t.Fatalf("encoded size %d exceeds MaxMultistepBytes + %d", n, framing)
	}
	steps[1].Body = "x"
	if err := ProbeSpec(p); err == nil {
		t.Fatal("one more byte must exceed MaxMultistepBytes")
	}
}

func TestProbeSpecNormalisesNewFields(t *testing.T) {
	p := p2Spec("dns", "example.com", func(p *ovpv1.ProbeSpec) {
		p.DnsType = "aaaa\n"
		p.Steps = []*ovpv1.HttpStep{{Url: "http://h/"}}
	})
	if err := ProbeSpec(p); err != nil {
		t.Fatalf("ProbeSpec() error = %v", err)
	}
	if p.DnsType != "AAAA" {
		t.Errorf("DnsType = %q, want AAAA", p.DnsType)
	}
	if p.Steps != nil {
		t.Errorf("Steps kept on a non-multistep probe")
	}

	m := p2Spec("multistep", "", p2Steps(&ovpv1.HttpStep{Method: "post", Url: "http://h/"}, &ovpv1.HttpStep{Url: "http://h/"}))
	if err := ProbeSpec(m); err != nil {
		t.Fatalf("ProbeSpec() error = %v", err)
	}
	if m.Steps[0].Method != "POST" || m.Steps[1].Method != "GET" {
		t.Errorf("methods = %q, %q; want POST, GET", m.Steps[0].Method, m.Steps[1].Method)
	}
}

func TestProbeResultValue(t *testing.T) {
	tests := []struct {
		name      string
		in        *ovpv1.ProbeResult
		wantValue float64
		wantHas   bool
	}{
		{"kept", &ovpv1.ProbeResult{Value: 12.5, HasValue: true}, 12.5, true},
		{"negative kept", &ovpv1.ProbeResult{Value: -1, HasValue: true}, -1, true},
		{"value without flag cleared", &ovpv1.ProbeResult{Value: 7}, 0, false},
		{"nan dropped", &ovpv1.ProbeResult{Value: math.NaN(), HasValue: true}, 0, false},
		{"inf dropped", &ovpv1.ProbeResult{Value: math.Inf(1), HasValue: true}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ProbeResultValue(tt.in)
			if tt.in.Value != tt.wantValue || tt.in.HasValue != tt.wantHas {
				t.Errorf("got (%v, %v), want (%v, %v)", tt.in.Value, tt.in.HasValue, tt.wantValue, tt.wantHas)
			}
		})
	}
}

func TestReportCleansProbeResultValue(t *testing.T) {
	r := &ovpv1.Report{ProbeResults: []*ovpv1.ProbeResult{
		{ProbeId: 1, Ok: true, Value: math.NaN(), HasValue: true},
		{ProbeId: 2, Ok: true, Value: 30, HasValue: true},
	}}
	if err := Report(r); err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	if r.ProbeResults[0].HasValue || r.ProbeResults[0].Value != 0 {
		t.Errorf("NaN value survived: %+v", r.ProbeResults[0])
	}
	if !r.ProbeResults[1].HasValue || r.ProbeResults[1].Value != 30 {
		t.Errorf("finite value lost: %+v", r.ProbeResults[1])
	}
}
