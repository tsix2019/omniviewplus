package probe

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Pinger sends count ICMP echo requests to ip, waiting at most per for each
// reply. It returns how many replies arrived and their average round trip.
type Pinger interface {
	Ping(ctx context.Context, ip net.IP, count int, per time.Duration) (received int, avg time.Duration, err error)
}

// FamilyPinger is a Pinger that cannot reach every address family (IPv6 on
// Windows, or on a host where no ICMPv6 socket opens). The icmp probe then
// pings the first allowed address it can reach. A Pinger without this method
// is taken to reach both families.
type FamilyPinger interface {
	Pinger
	CanPing(ip net.IP) bool
}

// ContainerInspector reports the state ("running", "exited", ...) and the
// health ("", "healthy", "unhealthy", "starting") of a container.
//
// An inspector whose runtime may come and go (a socket that appears after
// the agent started) also implements Available() bool; Capabilities then
// declares probe.container only while it reports true. The agent's Docker
// inspector keeps reporting true once the socket has been seen.
type ContainerInspector interface {
	InspectContainer(ctx context.Context, name string) (state, health string, err error)
}

// containersAvailable reports whether container probes can run now.
func (r *Runner) containersAvailable() bool {
	if r.Containers == nil {
		return false
	}
	if a, ok := r.Containers.(interface{ Available() bool }); ok {
		return a.Available()
	}
	return true
}

// Runner executes probes. The zero value runs the phase-1 kinds with every
// network target blocked; set Allow to open targets up. It is safe for
// concurrent use as long as its fields are not changed after the first Run.
type Runner struct {
	Allow         Allowlist          // nil blocks every network target
	Clock         clock.Clock        // nil means clock.Real()
	Resolver      Resolver           // nil means net.DefaultResolver
	Pinger        Pinger             // nil: icmp is not available
	Containers    ContainerInspector // nil: container probes are not available
	RootCAs       *x509.CertPool     // nil means the system roots
	BlockedDetail string             // "" means "blocked by agent allowlist"

	// AllowWrite lets multistep steps use POST, PUT and DELETE and send a
	// request body. Without it only GET and HEAD without a body are sent
	// and other steps fail before anything goes out. An agent sets it only
	// when its owner opted in locally (probe_write), so that a hub cannot
	// make agents write to services in their allowlist.
	AllowWrite bool

	// BlockedBy names the runner in refusals of the write policy:
	// "blocked by <BlockedBy>: ...". "" means "agent"; the hub sets "hub".
	BlockedBy string

	// Log receives what the result cannot carry, such as the stack of an
	// executor that panicked. nil logs nothing.
	Log *slog.Logger
}

// execFunc runs one probe kind. Executors register themselves in init().
type execFunc func(r *Runner, ctx context.Context, spec *ovpv1.ProbeSpec) Result

// executors maps a probe kind to its executor. An http probe that carries a
// JSON condition uses the key "http_json". Kinds without an entry are run by
// the phase-1 implementation (std.run).
var executors = map[string]execFunc{}

type blockAll struct{}

func (blockAll) Allowed(kind, _ string) bool { return kind == KindProcess }

func (r *Runner) allow() Allowlist {
	if r.Allow == nil {
		return blockAll{}
	}
	return r.Allow
}

func (r *Runner) clock() clock.Clock {
	if r.Clock == nil {
		return clock.Real()
	}
	return r.Clock
}

func (r *Runner) resolver() Resolver {
	if r.Resolver == nil {
		return net.DefaultResolver
	}
	return r.Resolver
}

func (r *Runner) blockedDetail() string {
	if r.BlockedDetail == "" {
		return errBlocked.Error()
	}
	return r.BlockedDetail
}

func (r *Runner) blockedBy() string {
	if r.BlockedBy == "" {
		return "agent"
	}
	return r.BlockedBy
}

func executorKey(spec *ovpv1.ProbeSpec) string {
	if spec.GetKind() == KindHTTP && spec.GetJsonPath() != "" {
		return "http_json"
	}
	return spec.GetKind()
}

// Run executes one probe.
func (r *Runner) Run(ctx context.Context, spec *ovpv1.ProbeSpec) Result {
	fn, ok := executors[executorKey(spec)]
	if !ok {
		base := std
		if r.RootCAs != nil {
			cp := *std
			cp.roots = r.RootCAs // HTTPS probes also trust OVP_CA_FILE
			base = &cp
		}
		res := base.run(ctx, spec, r.allow())
		if res.Detail == errBlocked.Error() {
			res.Detail = r.blockedDetail()
		}
		return res
	}

	timeout := time.Duration(spec.GetTimeoutSec()) * time.Second
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if timeout > maxTimeout {
		timeout = maxTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	res := r.exec(ctx, fn, spec)
	if res.LatencyMS == 0 && spec.GetKind() != "icmp" {
		res.LatencyMS = uint32(time.Since(start) / time.Millisecond)
	}
	res.Detail = strings.ToValidUTF8(validate.CleanString(res.Detail, maxDetailLen), "")
	return res
}

// exec calls an executor and turns a panic into a failed result, so one bad
// probe cannot take the agent or the hub down.
func (r *Runner) exec(ctx context.Context, fn execFunc, spec *ovpv1.ProbeSpec) (res Result) {
	defer func() {
		if v := recover(); v != nil {
			kind := validate.CleanString(spec.GetKind(), 32)
			if r.Log != nil {
				r.Log.Error("probe executor panicked", "kind", kind, "probe_id", spec.GetId(),
					"panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			}
			res = Result{Detail: kind + ": internal error"}
		}
	}()
	return fn(r, ctx, spec)
}

// pin resolves host and returns one address the allowlist accepts. Callers
// connect to that address only, never to the host name, so a second DNS
// answer cannot redirect the connection. The rules are those of the phase-1
// guard: a host name listed in the allowlist is accepted by name, otherwise
// every resolved address is checked.
func (r *Runner) pin(ctx context.Context, kind, host string) (net.IP, error) {
	return r.pinWhere(ctx, kind, host, nil)
}

// errNoUsableAddress means the allowlist accepted addresses of the target,
// but none the caller can use (usable said no to each of them).
var errNoUsableAddress = errors.New("no usable address")

// pinWhere is pin restricted to addresses for which usable (nil: any)
// returns true. The allowlist is applied first: when it refuses every
// address the result is errBlocked, when it accepts some but none is usable
// errNoUsableAddress.
func (r *Runner) pinWhere(ctx context.Context, kind, host string, usable func(net.IP) bool) (net.IP, error) {
	allow := r.allow()
	var addrs []netip.Addr
	byName := false
	if addr, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{addr}
	} else {
		addrs, err = r.resolver().LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("%w for %s", errNoAddresses, host)
		}
		byName = allow.Allowed(kind, host)
	}
	allowed := false
	for _, a := range addrs {
		a = a.Unmap().WithZone("")
		if !byName && !allow.Allowed(kind, a.String()) {
			continue
		}
		allowed = true
		if ip := net.IP(a.AsSlice()); usable == nil || usable(ip) {
			return ip, nil
		}
	}
	if allowed {
		return nil, errNoUsableAddress
	}
	return nil, errBlocked
}

// fail turns an executor error into a Result. A refusal by the allowlist gets
// the fixed "blocked" text; anything else is prefixed with the probe kind.
func (r *Runner) fail(prefix string, err error) Result {
	if errors.Is(err, errBlocked) {
		return Result{Detail: r.blockedDetail()}
	}
	return Result{Detail: prefix + ": " + err.Error()}
}

// RequiredCapability returns the capability an agent must declare before the
// hub may send it a probe of this kind, or "" for the kinds every agent runs
// (http without a JSON condition, tcp, process) and for hub-only kinds.
func RequiredCapability(kind string, hasJSONPath bool) string {
	switch kind {
	case KindHTTP:
		if hasJSONPath {
			return capability.ProbeHTTPJSON
		}
	case "icmp":
		return capability.ProbeICMP
	case "dns":
		return capability.ProbeDNS
	case "tls":
		return capability.ProbeTLS
	case "container":
		return capability.ProbeContainer
	case "multistep":
		return capability.ProbeMultistep
	}
	return ""
}

// Capabilities lists the probe capabilities of this runner: one per
// registered executor whose backend (Pinger, Containers) is present, and for
// Containers available now. Ask again for each Hello.
func (r *Runner) Capabilities() []string {
	var out []string
	add := func(key, c string, usable bool) {
		if _, ok := executors[key]; ok && usable {
			out = append(out, c)
		}
	}
	add("icmp", capability.ProbeICMP, r.Pinger != nil)
	add("dns", capability.ProbeDNS, true)
	add("tls", capability.ProbeTLS, true)
	add("container", capability.ProbeContainer, r.containersAvailable())
	add("multistep", capability.ProbeMultistep, true)
	add("http_json", capability.ProbeHTTPJSON, true)
	return out
}

// Supports reports whether this runner can execute spec.
func (r *Runner) Supports(spec *ovpv1.ProbeSpec) bool {
	hasJSON := spec.GetJsonPath() != ""
	switch spec.GetKind() {
	case KindTCP, KindProcess:
		return true
	case KindHTTP:
		if !hasJSON {
			return true
		}
	}
	need := RequiredCapability(spec.GetKind(), hasJSON)
	return need != "" && capability.Has(r.Capabilities(), need)
}
