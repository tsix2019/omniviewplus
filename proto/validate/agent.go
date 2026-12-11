package validate

import (
	"bytes"
	"encoding/json"
	"math"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// Size limits of the inventory payloads.
const (
	MaxHardwareBytes = 64 << 10
	MaxNetInfoBytes  = 8 << 10
)

// Field limits, in characters.
const (
	maxHostname     = 255
	maxPlatform     = 128
	maxKernel       = 128
	maxAgentVersion = 64
	maxNameHint     = 255
	maxDetail       = 256
	maxToken        = 32  // os, arch, install_type
	maxUnsupported  = 256 // entries kept in Hello.unsupported_metrics
)

// Hello sanitises h in place. It returns an error when h cannot be repaired:
// a zero protocol version, an unknown install type, or an os/arch that is not
// a short lower-case token.
func Hello(h *ovpv1.Hello) error {
	if h == nil {
		return invalid("hello: nil message")
	}
	if h.Protocol == 0 {
		return invalid("hello: protocol is 0")
	}

	h.InstallType = CleanString(h.InstallType, maxToken)
	switch h.InstallType {
	case "binary", "docker", "package":
	default:
		return invalid("hello: unknown install_type %q", h.InstallType)
	}
	h.Os = CleanString(h.Os, maxToken)
	if !isToken(h.Os) {
		return invalid("hello: bad os %q", h.Os)
	}
	h.Arch = CleanString(h.Arch, maxToken)
	if !isToken(h.Arch) {
		return invalid("hello: bad arch %q", h.Arch)
	}

	h.AgentVersion = CleanString(h.AgentVersion, maxAgentVersion)
	h.Hostname = CleanString(h.Hostname, maxHostname)
	h.Platform = CleanString(h.Platform, maxPlatform)
	h.Kernel = CleanString(h.Kernel, maxKernel)
	h.NameHint = CleanString(h.NameHint, maxNameHint)

	kept := h.UnsupportedMetrics[:0]
	seen := make(map[string]struct{}, min(len(h.UnsupportedMetrics), maxUnsupported))
	for _, m := range h.UnsupportedMetrics {
		if len(kept) >= maxUnsupported {
			break
		}
		if !MetricName(m) {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		kept = append(kept, m)
	}
	clear(h.UnsupportedMetrics[len(kept):])
	h.UnsupportedMetrics = kept
	h.Capabilities = Capabilities(h.Capabilities)
	return nil
}

// isToken reports whether s is 1-32 characters of [a-z0-9_].
func isToken(s string) bool {
	if len(s) < 1 || len(s) > maxToken {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// Report sanitises r in place and drops invalid samples and probe results.
// It returns an error when the frame exceeds MaxSamples or MaxProbeResults.
//
// A sample is dropped when its metric name is invalid or its value is NaN or
// infinite. Labels are cleaned and truncated; percentages are clamped to
// 0-100. A probe result is dropped when its probe_id is not positive.
func Report(r *ovpv1.Report) error {
	if r == nil {
		return invalid("report: nil message")
	}
	if len(r.Samples) > MaxSamples {
		return invalid("report: %d samples, limit %d", len(r.Samples), MaxSamples)
	}
	if len(r.ProbeResults) > MaxProbeResults {
		return invalid("report: %d probe results, limit %d", len(r.ProbeResults), MaxProbeResults)
	}

	samples := r.Samples[:0]
	for _, s := range r.Samples {
		if s == nil || !MetricName(s.Metric) || math.IsNaN(s.Value) || math.IsInf(s.Value, 0) {
			continue
		}
		s.Label = CleanString(s.Label, metrics.MaxLabelLen)
		if metrics.IsPercent(s.Metric) {
			s.Value = min(max(s.Value, 0), 100)
		}
		samples = append(samples, s)
	}
	clear(r.Samples[len(samples):])
	r.Samples = samples

	results := r.ProbeResults[:0]
	for _, p := range r.ProbeResults {
		if p == nil || p.ProbeId <= 0 {
			continue
		}
		p.Detail = CleanString(p.Detail, maxDetail)
		ProbeResultValue(p)
		results = append(results, p)
	}
	clear(r.ProbeResults[len(results):])
	r.ProbeResults = results
	return nil
}

// Hardware checks that h carries a JSON object of at most MaxHardwareBytes.
func Hardware(h *ovpv1.Hardware) error {
	if h == nil {
		return invalid("hardware: nil message")
	}
	return jsonObject("hardware", h.Json, MaxHardwareBytes)
}

// NetInfo checks that n carries a JSON object of at most MaxNetInfoBytes.
func NetInfo(n *ovpv1.NetInfo) error {
	if n == nil {
		return invalid("netinfo: nil message")
	}
	return jsonObject("netinfo", n.Json, MaxNetInfoBytes)
}

func jsonObject(what string, b []byte, limit int) error {
	if len(b) == 0 {
		return invalid("%s: empty json", what)
	}
	if len(b) > limit {
		return invalid("%s: json is %d bytes, limit %d", what, len(b), limit)
	}
	if !json.Valid(b) {
		return invalid("%s: malformed json", what)
	}
	if bytes.TrimLeft(b, " \t\r\n")[0] != '{' {
		return invalid("%s: json is not an object", what)
	}
	return nil
}
