package validate

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// Probe limits.
const (
	MinProbeIntervalSec = 10
	MaxProbeIntervalSec = 3600
	MinProbeTimeoutSec  = 1
	MaxProbeTimeoutSec  = 30

	maxProbeTarget  = 1024
	maxProbeExpect  = 256
	maxProcessName  = 255
	minExpectStatus = 100
	maxExpectStatus = 599
)

// ProbeSpec sanitises p in place and checks it. It returns an error when the
// kind is unknown, the target does not fit the kind, or the interval, timeout
// or expected status is out of range. Out-of-range numbers are rejected, not
// clamped, so that the API can report them to the user.
//
// Targets: http needs an absolute http:// or https:// URL, tcp needs
// host:port, process needs a bare process name without a path.
func ProbeSpec(p *ovpv1.ProbeSpec) error {
	if p == nil {
		return invalid("probe: nil message")
	}
	p.Kind = CleanString(p.Kind, maxToken)
	p.Target = CleanString(p.Target, maxProbeTarget)
	p.Expect = CleanString(p.Expect, maxProbeExpect)

	if p.Target == "" {
		return invalid("probe: empty target")
	}
	switch p.Kind {
	case "http":
		u, err := url.Parse(p.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return invalid("probe: http target must be an http:// or https:// URL")
		}
	case "tcp":
		host, port, err := net.SplitHostPort(p.Target)
		if err != nil || host == "" {
			return invalid("probe: tcp target must be host:port")
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return invalid("probe: tcp port must be 1-65535")
		}
	case "process":
		if strings.ContainsAny(p.Target, `/\`) || len(p.Target) > maxProcessName {
			return invalid("probe: process target must be a process name without a path")
		}
	default:
		return invalid("probe: unknown kind %q", p.Kind)
	}

	if p.IntervalSec < MinProbeIntervalSec || p.IntervalSec > MaxProbeIntervalSec {
		return invalid("probe: interval_sec %d out of range %d-%d", p.IntervalSec, MinProbeIntervalSec, MaxProbeIntervalSec)
	}
	if p.TimeoutSec < MinProbeTimeoutSec || p.TimeoutSec > MaxProbeTimeoutSec {
		return invalid("probe: timeout_sec %d out of range %d-%d", p.TimeoutSec, MinProbeTimeoutSec, MaxProbeTimeoutSec)
	}
	if p.ExpectStatus != 0 && (p.ExpectStatus < minExpectStatus || p.ExpectStatus > maxExpectStatus) {
		return invalid("probe: expect_status %d must be 0 or %d-%d", p.ExpectStatus, minExpectStatus, maxExpectStatus)
	}
	return nil
}
