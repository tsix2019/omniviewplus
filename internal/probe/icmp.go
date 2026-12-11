package probe

import (
	"context"
	"errors"
	"math"
	"net"
	"strings"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	icmpDefaultCount = 4
	icmpMaxCount     = 10
	icmpMaxWait      = 2 * time.Second
)

func init() {
	executors["icmp"] = (*Runner).runICMP
}

// lostError is returned by a Pinger when no reply arrived and it knows more
// than "timed out": the last send error or ICMP status. The probe still
// reports 100% packet loss, with the cause appended to the detail.
type lostError struct{ cause error }

func (e *lostError) Error() string { return e.cause.Error() }
func (e *lostError) Unwrap() error { return e.cause }

// runICMP sends count echo requests to the target's first allowed address.
// The value is the packet loss in percent, the latency the average round
// trip; the probe passes while at least one reply arrives. No privilege is
// requested (D9): without a Pinger the probe fails with a fixed detail, and
// the agent does not declare probe.icmp.
func (r *Runner) runICMP(ctx context.Context, spec *ovpv1.ProbeSpec) Result {
	if r.Pinger == nil {
		return Result{Detail: "icmp: not available on this host"}
	}
	// A dual-stack name often resolves to IPv6 first; ping the first allowed
	// address of a family this host can ping, and fail only when there is
	// none (spec clarification 6: IPv6-only targets on Windows).
	var usable func(net.IP) bool
	if fp, ok := r.Pinger.(FamilyPinger); ok {
		usable = fp.CanPing
	}
	ip, err := r.pinWhere(ctx, "icmp", strings.TrimSpace(spec.GetTarget()), usable)
	if errors.Is(err, errNoUsableAddress) {
		return Result{Detail: "icmp: the target has no IPv4 address and this host cannot send IPv6 echo requests"}
	}
	if err != nil {
		return r.fail("icmp", err)
	}
	count := int(spec.GetCount())
	if count <= 0 {
		count = icmpDefaultCount
	}
	if count > icmpMaxCount {
		count = icmpMaxCount
	}
	// Split what is left of the probe timeout between the echo requests.
	per := icmpMaxWait
	if deadline, ok := ctx.Deadline(); ok {
		if share := time.Until(deadline) / time.Duration(count); share < per {
			per = share
		}
	}
	if per <= 0 {
		per = time.Millisecond
	}

	received, avg, err := r.Pinger.Ping(ctx, ip, count, per)
	var lost *lostError
	if errors.As(err, &lost) {
		received, avg, err = 0, 0, nil
	}
	if err != nil {
		return Result{Detail: "icmp: " + err.Error()}
	}
	res := Result{
		Value:     float64(count-received) / float64(count) * 100,
		HasValue:  true,
		LatencyMS: uint32(math.Round(float64(avg) / float64(time.Millisecond))),
	}
	if received == 0 {
		res.Detail = "icmp: 100% packet loss"
		if lost != nil {
			res.Detail += " (" + lost.cause.Error() + ")"
		}
		return res
	}
	res.OK = true
	return res
}
