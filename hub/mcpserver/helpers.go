package mcpserver

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ratelimit"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Shared parts of the MCP tools: device lookup, time ranges, downsampling,
// the call budget, and the cleaning every string gets before an AI client
// sees it.

// userError carries a message meant for the AI client (bad argument, unknown
// device, ...). Any other error is reported as "internal error".
type userError struct{ msg string }

func (e *userError) Error() string { return e.msg }

func userErrorf(format string, a ...any) error { return &userError{msg: fmt.Sprintf(format, a...)} }

type deviceLister interface {
	ListDevices(ctx context.Context) ([]store.Device, error)
}

func describe(ds []store.Device) string {
	parts := make([]string, 0, len(ds))
	for _, d := range ds {
		if g := cleanText(d.Group); g != "" {
			parts = append(parts, fmt.Sprintf("%d (%s, group %s)", d.ID, cleanText(d.Name), g))
		} else {
			parts = append(parts, fmt.Sprintf("%d (%s)", d.ID, cleanText(d.Name)))
		}
	}
	return strings.Join(parts, "; ")
}

// resolveDevice finds a device by ID, then exact name, then name ignoring
// case. Names matching several devices, or none, are a userError that tells
// the client what to call instead.
func resolveDevice(ctx context.Context, st deviceLister, ref string) (store.Device, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return store.Device{}, userErrorf("device is required: pass a device ID or name (see list_devices)")
	}
	devs, err := st.ListDevices(ctx)
	if err != nil {
		return store.Device{}, err
	}
	// Only the canonical form is an ID: "007" or "+7" may be a device name
	// and fall through to the name lookup.
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil && strconv.FormatInt(id, 10) == ref {
		for _, d := range devs {
			if d.ID == id {
				return d, nil
			}
		}
	}
	// The client's ref is echoed (quoted) in the messages below, at most
	// maxTextRunes characters of it.
	shown := cutRunes(ref, maxTextRunes)
	pick := func(match func(store.Device) bool) []store.Device {
		var out []store.Device
		for _, d := range devs {
			if match(d) {
				out = append(out, d)
			}
		}
		return out
	}
	for _, match := range []func(store.Device) bool{
		func(d store.Device) bool { return d.Name == ref },
		func(d store.Device) bool { return strings.EqualFold(d.Name, ref) },
	} {
		switch m := pick(match); {
		case len(m) == 1:
			return m[0], nil
		case len(m) > 1:
			return store.Device{}, userErrorf("more than one device is named %q; call again with the device ID, one of: %s", shown, describe(m))
		}
	}
	lower := strings.ToLower(ref)
	similar := pick(func(d store.Device) bool { return strings.Contains(strings.ToLower(d.Name), lower) })
	if len(similar) > 5 {
		similar = similar[:5]
	}
	if len(similar) > 0 {
		return store.Device{}, userErrorf("no device with ID or name %q; similar devices: %s", shown, describe(similar))
	}
	return store.Device{}, userErrorf("no device with ID or name %q; use list_devices to see all devices", shown)
}

const (
	// maxPoints caps the points query_metric returns. store.QueryRange has
	// already picked the table (raw, 1-minute or 1-hour rollups) that fits
	// the range; downsample only thins that result.
	maxPoints = 200
	minRange  = 5 * time.Minute
	maxRange  = 365 * 24 * time.Hour
)

var rangeRe = regexp.MustCompile(`^([1-9][0-9]{0,3})([mhdw])$`)

var rangeUnits = map[string]time.Duration{"m": time.Minute, "h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour}

// parseRange reads spans such as 30m, 24h, 7d or 2w.
func parseRange(s string) (time.Duration, error) {
	m := rangeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, userErrorf("range %q is not valid: use a number followed by m, h, d or w, e.g. 30m, 24h, 7d", s)
	}
	n, _ := strconv.Atoi(m[1])
	d := time.Duration(n) * rangeUnits[m[2]]
	if d < minRange || d > maxRange {
		return 0, userErrorf("range %q is out of bounds: use 5m to 365d", s)
	}
	return d, nil
}

// downsample merges neighbouring points so that at most limit remain: groups
// of k = ceil(n/limit) points become one, with the first TS, the mean Avg
// and the largest Max. It always returns a new, non-nil slice.
func downsample(pts []store.Point, limit int) []store.Point {
	limit = max(limit, 1)
	if len(pts) <= limit {
		out := make([]store.Point, len(pts))
		copy(out, pts)
		return out
	}
	k := (len(pts) + limit - 1) / limit
	out := make([]store.Point, 0, (len(pts)+k-1)/k)
	for i := 0; i < len(pts); i += k {
		g := pts[i:min(i+k, len(pts))]
		p := store.Point{TS: g[0].TS, Max: g[0].Max}
		sum := 0.0
		for _, q := range g {
			sum += q.Avg
			p.Max = max(p.Max, q.Max)
		}
		p.Avg = sum / float64(len(g))
		out = append(out, p)
	}
	return out
}

type pointStats struct{ Min, Max, Avg float64 }

// statsOf summarises pts: the smallest Avg, the largest Max and the mean Avg.
// ok is false when there are no points.
func statsOf(pts []store.Point) (s pointStats, ok bool) {
	if len(pts) == 0 {
		return pointStats{}, false
	}
	s = pointStats{Min: pts[0].Avg, Max: pts[0].Max}
	sum := 0.0
	for _, p := range pts {
		s.Min = min(s.Min, p.Avg)
		s.Max = max(s.Max, p.Max)
		sum += p.Avg
	}
	s.Avg = sum / float64(len(pts))
	return s, true
}

// CallsPerMinute is the tool call budget of one API token.
const CallsPerMinute = 60

// newCallLimiter returns the per-token call budget: a sliding minute from
// internal/ratelimit (preflight A16, D20), keyed by the token hash. A hex
// hash is not an address, so ratelimit.Key uses it as is.
func newCallLimiter(clk clock.Clock) *ratelimit.Window {
	return ratelimit.NewWindow(clk, CallsPerMinute, time.Minute)
}

// maxProbes caps list_probes: store.MCPProbes has no LIMIT.
const maxProbes = 500

// capList returns at most limit items of xs, never nil, and whether any
// were cut.
func capList[T any](xs []T, limit int) ([]T, bool) {
	if len(xs) > limit {
		return xs[:limit:limit], true
	}
	if xs == nil {
		return []T{}, false
	}
	return xs, false
}

const (
	maxTextRunes   = 1024 // names, titles, targets
	maxDetailRunes = 4096 // alert details
)

// singleLine turns line breaks and tabs into spaces, so text cleaned onto
// one line stays readable.
var singleLine = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// cleanText is how one-line text from the store (device, probe and alert
// names, alert titles, probe targets) reaches an AI client (D2): no control
// or bidi characters, no surrounding space, at most maxTextRunes characters
// ending in "…" when cut. The store keeps what agents and users sent, so
// the tool layer cleans again.
func cleanText(s string) string {
	return cutRunes(cleanLine(s), maxTextRunes)
}

// cleanLine is cleanText without the length cap.
func cleanLine(s string) string {
	s = singleLine.Replace(s)
	// len(s) bytes is at least the rune count: Clean never truncates here.
	return strings.TrimSpace(display.Clean(s, len(s)))
}

// cleanDetail is cleanText for multi-line text such as alert details: line
// breaks are kept as \n, tabs become spaces as in cleanText, at most
// maxDetailRunes characters.
func cleanDetail(s string) string {
	return cutRunes(cleanBlock(s), maxDetailRunes)
}

// cleanBlock is cleanDetail without the length cap.
func cleanBlock(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(display.CleanMultiline(s, len(s)))
}

// urlInText finds URLs in free text: a scheme, "://" and everything up to
// the next white space.
var urlInText = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://\S+`)

// redactText applies redactTarget's URL redaction to every URL in s. Alert
// titles and details quote probe targets (hub/alert probeDetail), and the
// needs-attention list copies them, so free text gets the same treatment
// as list_probes' targets.
func redactText(s string) string { return urlInText.ReplaceAllStringFunc(s, redactURL) }

// cleanFreeText is cleanText with the URLs in s redacted; cleanFreeDetail
// is the same for cleanDetail. Both redact before they cut, as
// redactTarget does.
func cleanFreeText(s string) string { return cutRunes(redactText(cleanLine(s)), maxTextRunes) }

func cleanFreeDetail(s string) string {
	return cutRunes(redactText(cleanBlock(s)), maxDetailRunes)
}

// cutRunes shortens s to limit characters, the last one "…", when it is
// longer.
func cutRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	i := 0
	for n := 0; n < limit-1; n++ {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return s[:i] + "…"
}

// redactTarget is how a probe target reaches an AI client: cleaned
// (cleanText), and for a URL without its user info (credentials), query and
// fragment; a removed query leaves "?…". Other targets (host:port, host
// names, container and process names) are returned cleaned. The length cap
// comes last: cutting first could drop the "@" that ends a long user info
// and leave the credential in place.
func redactTarget(target string) string {
	return cutRunes(redactURL(cleanLine(target)), maxTextRunes)
}

// redactURL is redactTarget on cleaned, uncut text.
func redactURL(t string) string {
	scheme, rest, ok := strings.Cut(t, "://")
	if !ok {
		return t
	}
	if u, err := url.Parse(t); err == nil && u.Host != "" {
		hadQuery := u.RawQuery != "" || u.ForceQuery
		u.User = nil
		u.RawQuery, u.ForceQuery = "", false
		u.Fragment, u.RawFragment = "", ""
		s := u.String()
		if hadQuery {
			s += "?…"
		}
		return s
	}
	// url.Parse refused it, so its structure is uncertain. Cut the query and
	// fragment, and everything up to the last "@" before them, which may
	// remove part of a path but never leaves credentials.
	main, hadQuery := rest, false
	if i := strings.IndexAny(main, "?#"); i >= 0 {
		main, hadQuery = main[:i], main[i] == '?'
	}
	if i := strings.LastIndex(main, "@"); i >= 0 {
		main = main[i+1:]
	}
	s := scheme + "://" + main
	if hadQuery {
		s += "?…"
	}
	return s
}

// timeString formats Unix milliseconds as UTC RFC 3339 with seconds; "" for
// ms <= 0 (never).
func timeString(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

// metricUnits holds the units the suffix rules of unitOf cannot tell, from
// the comments in proto/metrics.
var metricUnits = map[string]string{
	metrics.Uptime:            "s",
	metrics.ContainerCPU:      "%",
	metrics.ContainerMem:      "bytes",
	metrics.ContainerMemLimit: "bytes",
	metrics.TrafficUsed:       "bytes",
	metrics.GPUPower:          "W",
	metrics.SmartPowerOnHours: "h",
	metrics.TrafficDaysLeft:   "days",
}

// unitOf is a hint for the AI client; unknown metrics, counts and states
// have no unit.
func unitOf(metric string) string {
	if u, ok := metricUnits[metric]; ok {
		return u
	}
	switch {
	case strings.HasSuffix(metric, ".usage"), strings.HasSuffix(metric, ".busy"), strings.HasSuffix(metric, "_pct"):
		return "%"
	case strings.HasSuffix(metric, "_bps"):
		return "bytes/s"
	case strings.HasSuffix(metric, ".used"), strings.HasSuffix(metric, ".total"),
		strings.HasSuffix(metric, "_used"), strings.HasSuffix(metric, "_total"):
		return "bytes"
	case strings.HasSuffix(metric, "_ms"):
		return "ms"
	case strings.HasPrefix(metric, "temp."), strings.HasSuffix(metric, ".temp"):
		return "°C"
	case strings.HasPrefix(metric, "fan."):
		return "rpm"
	}
	return ""
}
