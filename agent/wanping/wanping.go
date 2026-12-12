//go:build linux

// Package wanping measures latency and loss through each WAN interface of a
// router (phase 3 spec 2.3). Echo requests are bound to the WAN's network
// device, so every uplink of a multi-WAN router is measured on its own.
//
// Like the router collector that uses it, the package is built only on Linux
// (phase 3 decision P3-a).
package wanping

import (
	"context"
	"net/netip"
	"time"
)

const (
	Interval  = 30 * time.Second // one round, independent of the report interval
	Count     = 3                // echo requests per target and round
	PerPacket = time.Second      // wait for each reply
	MaxAge    = 3 * Interval     // older results are not reported

	maxParallel = 4
)

// Job is one interface/target pair.
type Job struct {
	Iface  string // logical interface, e.g. "wan"
	Device string // network device to bind to, e.g. "pppoe-wan"
	Target netip.Addr
}

// Label is the metric label "<interface>:<target>".
func (j Job) Label() string { return j.Iface + ":" + j.Target.String() }

// Result of one job in one round.
type Result struct {
	Job      Job
	Sent     int
	Received int
	Avg      time.Duration // average round trip of the replies received
	At       time.Time
}

// LossPct is the share of echo requests without a reply, in percent.
func (r Result) LossPct() float64 {
	if r.Sent <= 0 {
		return 100
	}
	return float64(r.Sent-r.Received) * 100 / float64(r.Sent)
}

// LatencyMS is the average round trip in milliseconds; false without replies.
func (r Result) LatencyMS() (float64, bool) {
	if r.Received <= 0 {
		return 0, false
	}
	return float64(r.Avg) / float64(time.Millisecond), true
}

// Pinger sends count echo requests to ip out of the named network device and
// waits at most per for each reply. Only failing to open or bind the socket
// is an error; when every request is lost it returns 0, 0, nil.
type Pinger interface {
	Ping(ctx context.Context, device string, ip netip.Addr, count int, per time.Duration) (received int, avg time.Duration, err error)
}
