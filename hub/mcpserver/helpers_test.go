package mcpserver

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeLister []store.Device

func (f fakeLister) ListDevices(context.Context) ([]store.Device, error) { return f, nil }

func TestResolveDevice(t *testing.T) {
	devs := fakeLister{
		{ID: 1, Name: "nas", Group: "home"},
		{ID: 2, Name: "web", Group: "office"},
		{ID: 3, Name: "web", Group: "lab"},
		{ID: 4, Name: "Pi-Hole"},
		{ID: 5, Name: "42"},
	}
	ctx := context.Background()
	ok := map[string]int64{"1": 1, " nas ": 1, "pi-hole": 4, "Pi-Hole": 4, "2": 2, "42": 5}
	for ref, want := range ok {
		d, err := resolveDevice(ctx, devs, ref)
		if err != nil || d.ID != want {
			t.Errorf("resolveDevice(%q) = %d, %v; want %d", ref, d.ID, err, want)
		}
	}

	_, err := resolveDevice(ctx, devs, "web")
	var ue *userError
	if !errors.As(err, &ue) || !strings.Contains(err.Error(), "2 (web, group office)") || !strings.Contains(err.Error(), "3 (web, group lab)") || !strings.Contains(err.Error(), "ID") {
		t.Fatalf("ambiguous name: %v", err)
	}
	_, err = resolveDevice(ctx, devs, "pi")
	if !errors.As(err, &ue) || !strings.Contains(err.Error(), "4 (Pi-Hole)") {
		t.Fatalf("unknown name with suggestions: %v", err)
	}
	_, err = resolveDevice(ctx, devs, "router")
	if !errors.As(err, &ue) || !strings.Contains(err.Error(), "list_devices") {
		t.Fatalf("unknown name: %v", err)
	}
	if _, err = resolveDevice(ctx, devs, "  "); !errors.As(err, &ue) {
		t.Fatalf("empty: %v", err)
	}
}

// TestResolveDeviceSuggestsAtMostFive: a broad partial name lists five
// devices, not the whole fleet.
func TestResolveDeviceSuggestsAtMostFive(t *testing.T) {
	var devs fakeLister
	for i := int64(1); i <= 8; i++ {
		devs = append(devs, store.Device{ID: i, Name: "node-" + string(rune('a'+i-1))})
	}
	_, err := resolveDevice(context.Background(), devs, "node")
	if err == nil || strings.Count(err.Error(), "node-") != 5 {
		t.Fatalf("suggestions: %v", err)
	}
}

// TestResolveDeviceCleansNames: names and groups an error message quotes go
// through display.Clean (D2), and a store failure is not a userError.
func TestResolveDeviceCleansNames(t *testing.T) {
	devs := fakeLister{
		{ID: 7, Name: "evil‮gpj.exe\x07", Group: "g⁦rp"},
		{ID: 8, Name: "evil‮gpj.exe\x07"},
	}
	_, err := resolveDevice(context.Background(), devs, "evil‮gpj.exe\x07")
	if err == nil || !strings.Contains(err.Error(), "7 (evilgpj.exe, group grp)") || !strings.Contains(err.Error(), "8 (evilgpj.exe)") {
		t.Fatalf("ambiguous name: %v", err)
	}
	if strings.ContainsAny(err.Error(), "‮⁦\x07") {
		t.Fatalf("message keeps control characters: %q", err.Error())
	}

	_, err = resolveDevice(context.Background(), failingLister{}, "nas")
	var ue *userError
	if err == nil || errors.As(err, &ue) {
		t.Fatalf("store failure = %v, want a plain error", err)
	}
}

// TestResolveDeviceCanonicalIDs: only the canonical form of a number is an
// ID; "007" and "+7" are names (Task 11 review M2). A long ref is echoed
// at most maxTextRunes characters long (M3).
func TestResolveDeviceCanonicalIDs(t *testing.T) {
	devs := fakeLister{{ID: 7, Name: "seven"}, {ID: 8, Name: "007"}, {ID: 9, Name: "+7"}}
	ctx := context.Background()
	for ref, want := range map[string]int64{"7": 7, "007": 8, "+7": 9} {
		if d, err := resolveDevice(ctx, devs, ref); err != nil || d.ID != want {
			t.Errorf("resolveDevice(%q) = %d, %v; want %d", ref, d.ID, err, want)
		}
	}
	if _, err := resolveDevice(ctx, devs, "07"); err == nil {
		t.Fatal(`"07" is neither an ID nor a name`)
	}

	_, err := resolveDevice(ctx, devs, strings.Repeat("z", 5000))
	if err == nil || strings.Count(err.Error(), "z") > maxTextRunes || !strings.Contains(err.Error(), "…") {
		t.Fatalf("long ref echoed: %d bytes", len(err.Error()))
	}
}

type failingLister struct{}

func (failingLister) ListDevices(context.Context) ([]store.Device, error) {
	return nil, errors.New("database is locked")
}

func TestParseRange(t *testing.T) {
	good := map[string]time.Duration{
		"5m": 5 * time.Minute, "90m": 90 * time.Minute, "24h": 24 * time.Hour,
		"7d": 7 * 24 * time.Hour, "2w": 14 * 24 * time.Hour, "365d": 365 * 24 * time.Hour,
	}
	for s, want := range good {
		if got, err := parseRange(s); err != nil || got != want {
			t.Errorf("parseRange(%q) = %v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "1m", "4m", "366d", "53w", "0h", "24", "h", "1.5h", "24H", "-1h", "1y", "10000m"} {
		var ue *userError
		if _, err := parseRange(s); !errors.As(err, &ue) {
			t.Errorf("parseRange(%q) = %v, want a userError", s, err)
		}
	}
}

func TestDownsampleAndStats(t *testing.T) {
	var pts []store.Point
	for i := 0; i < 400; i++ {
		pts = append(pts, store.Point{TS: int64(i) * 1000, Avg: float64(i % 10), Max: float64(i%10) + 0.5})
	}
	out := downsample(pts, maxPoints)
	if len(out) != 200 || out[0].TS != 0 || out[1].TS != 2000 || out[0].Avg != 0.5 || out[0].Max != 1.5 {
		t.Fatalf("len %d, first %+v, second %+v", len(out), out[0], out[1])
	}
	if n := len(downsample(append(pts, store.Point{TS: 400000}), 200)); n > 200 || n < 100 {
		t.Fatalf("401 points -> %d", n)
	}
	small := downsample(pts[:3], 200)
	small[0].Avg = 99
	if pts[0].Avg == 99 {
		t.Fatal("downsample must copy")
	}
	if empty := downsample(nil, 200); empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v", empty)
	}
	if n := len(downsample(pts, 0)); n != 1 {
		t.Fatalf("max 0 -> %d points, want 1", n)
	}

	s, ok := statsOf(pts)
	if !ok || s.Min != 0 || s.Max != 9.5 || s.Avg != 4.5 {
		t.Fatalf("stats = %+v %v", s, ok)
	}
	if _, ok := statsOf(nil); ok {
		t.Fatal("stats of nothing")
	}
}

// TestCallLimiter: the tool call budget is internal/ratelimit.Window
// (preflight A16), a sliding minute per token key.
func TestCallLimiter(t *testing.T) {
	t0 := time.UnixMilli(1_790_000_000_000)
	clk := clock.NewFake(t0)
	l := newCallLimiter(clk)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64) // token hashes
	for i := 0; i < CallsPerMinute; i++ {
		if ok, _ := l.Allow(a); !ok {
			t.Fatalf("call %d rejected", i)
		}
		clk.Advance(100 * time.Millisecond)
	}
	clk.Advance(30*time.Second - CallsPerMinute*100*time.Millisecond) // t0+30s
	if ok, _ := l.Allow(a); ok {
		t.Fatal("61st call within a minute accepted")
	}
	if ok, _ := l.Allow(b); !ok {
		t.Fatal("another token is limited separately")
	}
	// The first call leaves the window one minute after it was made.
	clk.Advance(30 * time.Second) // t0+60s
	if ok, _ := l.Allow(a); !ok {
		t.Fatal("a call one minute later must be accepted")
	}
	if ok, _ := l.Allow(a); ok {
		t.Fatal("only one slot was freed")
	}
}

func TestRedactTarget(t *testing.T) {
	cases := map[string]string{
		"https://user:secret@example.com/health?token=abc#x": "https://example.com/health?…",
		"https://example.com/":                               "https://example.com/",
		"http://10.0.0.5:8080/ping":                          "http://10.0.0.5:8080/ping",
		"127.0.0.1:5432":                                     "127.0.0.1:5432",
		"db.local:5432":                                      "db.local:5432",
		"nginx":                                              "nginx",
		"example.com":                                        "example.com",
		// Additions to the plan's cases.
		"http://example.com/a?":           "http://example.com/a?…",
		"https://token@example.com/#frag": "https://example.com/",
		"https://[2001:db8::1]:8443/x":    "https://[2001:db8::1]:8443/x",
		"https://u:p@exa‮mple.com/\x00ok": "https://example.com/ok",
		// url.Parse refuses these; credentials and query are still cut.
		"https://u:p@exa mple.com/a?k=v": "https://exa mple.com/a?…",
		"http://user:pa%zzss@host/x#y":   "http://host/x",
		"":                               "",
	}
	for in, want := range cases {
		if got := redactTarget(in); got != want {
			t.Errorf("redactTarget(%q) = %q, want %q", in, got, want)
		}
	}

	// User info longer than the length cap is still removed: the target is
	// redacted before it is cut (Task 11 review M1).
	for _, in := range []string{
		"https://" + strings.Repeat("s", 1100) + "@host/x",
		"https://user:" + strings.Repeat("p", 1100) + "@host/x?q=1",
		"https://user:" + strings.Repeat("p", 1100) + "@host:notaport/x",
	} {
		got := redactTarget(in)
		if strings.Contains(got, "sss") || strings.Contains(got, "ppp") || strings.Contains(got, "user") || !strings.Contains(got, "host") {
			t.Errorf("redactTarget(<%d chars>) = %q", len(in), got)
		}
	}
	long := redactTarget("https://example.com/" + strings.Repeat("a", 2000))
	if utf8.RuneCountInString(long) != maxTextRunes || !strings.HasSuffix(long, "…") {
		t.Fatalf("long target: %d runes", utf8.RuneCountInString(long))
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText("  disk‮ full\x07 on\r\nnas\t "); got != "disk full on nas" {
		t.Fatalf("cleanText = %q", got)
	}
	long := strings.Repeat("é", maxTextRunes+10)
	got := cleanText(long)
	if utf8.RuneCountInString(got) != maxTextRunes || !strings.HasSuffix(got, "…") {
		t.Fatalf("long text: %d runes, suffix %q", utf8.RuneCountInString(got), got[len(got)-3:])
	}
	if got := cleanText(strings.Repeat("x", maxTextRunes)); got != strings.Repeat("x", maxTextRunes) {
		t.Fatal("text at the cap must not be cut")
	}

	if got := cleanDetail(" line one\r\nline⁦ two\x1b[31m \n"); got != "line one\nline two[31m" {
		t.Fatalf("cleanDetail = %q", got)
	}
	// Tabs become spaces, as in cleanText (Task 11 review M4).
	if got := cleanDetail("a\tb\nc\td"); got != "a b\nc d" {
		t.Fatalf("cleanDetail tabs = %q", got)
	}
	got = cleanDetail(strings.Repeat("ab\n", maxDetailRunes))
	if utf8.RuneCountInString(got) != maxDetailRunes || !strings.HasSuffix(got, "…") {
		t.Fatalf("long detail: %d runes", utf8.RuneCountInString(got))
	}
}

func TestCapList(t *testing.T) {
	xs := []int{1, 2, 3, 4}
	if got, cut := capList(xs, 4); len(got) != 4 || cut {
		t.Fatalf("at the cap: %v %v", got, cut)
	}
	got, cut := capList(xs, 3)
	if len(got) != 3 || !cut || got[2] != 3 {
		t.Fatalf("over the cap: %v %v", got, cut)
	}
	if got, cut := capList([]int(nil), maxProbes); got == nil || len(got) != 0 || cut {
		t.Fatalf("nil: %#v %v", got, cut)
	}
}

func TestTimeStringAndUnitOf(t *testing.T) {
	if got := timeString(1_790_000_000_123); got != "2026-09-21T14:13:20Z" {
		t.Fatalf("timeString = %q", got)
	}
	if timeString(0) != "" || timeString(-5) != "" {
		t.Fatal("zero time must be empty")
	}
	units := map[string]string{
		"cpu.usage": "%", "disk.usage": "%", "diskio.busy": "%", "net.rx_bps": "bytes/s", "diskio.read_bps": "bytes/s",
		"mem.used": "bytes", "disk.total": "bytes", "net.rx_total": "bytes", "uptime": "s", "temp.celsius": "°C",
		"fan.rpm": "rpm", "load.1": "",
		// Additions to the plan's cases (proto/metrics comments).
		"cpu.core.usage": "%", "container.cpu": "%", "traffic.quota_pct": "%", "wan.loss_pct": "%", "smart.wear_pct": "%",
		"container.rx_bps": "bytes/s", "gpu.mem_used": "bytes", "gpu.mem_total": "bytes", "container.mem": "bytes",
		"container.mem_limit": "bytes", "traffic.used": "bytes", "pool.used": "bytes", "swap.total": "bytes",
		"gpu.temp": "°C", "smart.temp": "°C", "wan.latency_ms": "ms", "gpu.power": "W",
		"smart.power_on_hours": "h", "traffic.days_left": "days", "svc.failed": "", "smart.health": "", "wan.up": "",
	}
	for m, want := range units {
		if got := unitOf(m); got != want {
			t.Errorf("unitOf(%q) = %q, want %q", m, got, want)
		}
	}
}

// TestRedactText: URLs inside free text (alert details quote probe
// targets) lose user info, query and fragment; the rest is kept.
func TestRedactText(t *testing.T) {
	cases := map[string]string{
		"http probe https://u:p@example.com/h?token=abc failed 3 times in a row": "http probe https://example.com/h?… failed 3 times in a row",
		"a http://x.org/?k=v and ftp://user:pw@files.local/a#f end":              "a http://x.org/?… and ftp://files.local/a end",
		"tcp probe db.local:5432 failed":                                         "tcp probe db.local:5432 failed",
		"no url here":                                                            "no url here",
	}
	for in, want := range cases {
		if got := redactText(in); got != want {
			t.Errorf("redactText(%q) = %q, want %q", in, got, want)
		}
	}
	// Cleaning, then redaction, then the cap: a long credential never
	// survives the cut.
	long := "probe https://u:" + strings.Repeat("p", 5000) + "@host/x?q=1\nline\ttwo"
	for _, got := range []string{cleanFreeText(long), cleanFreeDetail(long)} {
		if strings.Contains(got, "ppp") || !strings.Contains(got, "https://host/x?…") {
			t.Errorf("long credential: %q", got)
		}
	}
	if got := cleanFreeDetail("a\tb\nhttps://u:p@h/x"); got != "a b\nhttps://h/x" {
		t.Errorf("cleanFreeDetail = %q", got)
	}
}
