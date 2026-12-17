package alert

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestAnomalyVerdict(t *testing.T) {
	// The baseline of the worked example: mean 42, sigma 3.4960295.
	// Trigger band (T=3) [31.5119, 52.4881]; recovery band (T-1=2) [35.0079, 48.9921].
	b := baseline.Baseline{Mean: 42, Sigma: 3.4960294939, N: 10}
	cases := []struct {
		name          string
		cur, t        float64
		op            string
		both          bool
		breach, recov bool
	}{
		{"high: above the trigger band", 52.5, 3, ">", false, true, false},
		{"high: between the bands", 50, 3, ">", false, false, false},
		{"high: inside the recovery band", 48.99, 3, ">", false, false, true},
		{"high: a drop is ignored", 31, 3, ">", false, false, true},
		{"low: below the trigger band", 31, 3, "<", false, true, false},
		{"low: between the bands", 33, 3, "<", false, false, false},
		{"low: inside the recovery band", 36, 3, "<", false, false, true},
		{"low: a rise is ignored", 52.5, 3, "<", false, false, true},
		{"both: high side", 52.5, 3, "<", true, true, false},
		{"both: low side", 31, 3, ">", true, true, false},
		{"both: normal", 42, 3, ">", true, false, true},
		{"both: between the bands on the high side", 50, 3, "<", true, false, false},
		// Decision P5-q: the recovery band is max(T-1, T/2) sigma. At T=1
		// it is half a sigma, [40.2520, 43.7480], not the mean alone.
		{"T=1: breach just above one sigma", 45.5, 1, ">", false, true, false},
		{"T=1: within half a sigma recovers", 43.7, 1, ">", false, false, true},
		{"T=1: beyond half a sigma does not", 43.8, 1, ">", false, false, false},
		{"T=1: at the mean", 42, 1, ">", false, false, true},
		{"T=1 both: breach below", 38.4, 1, ">", true, true, false},
		{"T=1 both: breach above", 45.6, 1, "<", true, true, false},
		{"T=1 both: near the mean recovers", 42.3, 1, ">", true, false, true},
		{"T=1 both: just inside the low recovery edge", 40.3, 1, ">", true, false, true},
		{"T=1 both: between the bands on the low side", 40.2, 1, ">", true, false, false},
		{"T=1 both: between the bands on the high side", 43.8, 1, "<", true, false, false},
		// T=1.5: max(0.5, 0.75) = 0.75 sigma, [39.3780, 44.6220].
		{"T=1.5 both: inside the recovery band", 44.6, 1.5, ">", true, false, true},
		{"T=1.5 both: outside the recovery band", 44.7, 1.5, ">", true, false, false},
		// T=2 is unchanged: T-1 = 1 sigma, [38.5040, 45.4960].
		{"T=2: inside the recovery band", 45.49, 2, ">", false, false, true},
		{"T=2: outside the recovery band", 45.5, 2, ">", false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			breach, recov := anomalyVerdict(c.cur, b, c.t, c.op, c.both)
			if breach != c.breach || recov != c.recov {
				t.Fatalf("verdict = (breach %v, recovered %v), want (%v, %v)", breach, recov, c.breach, c.recov)
			}
		})
	}
}

func TestAnomalyDetail(t *testing.T) {
	b := baseline.Baseline{Mean: 42, Sigma: 3.4960294939, N: 10}
	r := &store.AlertRule{Metric: "cpu.usage", Threshold: 3}
	if got, want := anomalyDetail(r, "", 52.5, b), "cpu.usage = 52.5 (baseline mean 42, expected 31.51 to 52.49, sensitivity 3)"; got != want {
		t.Fatalf("detail = %q\n  want %q", got, want)
	}
	r = &store.AlertRule{Metric: "disk.usage", Threshold: 2.5}
	if got, want := anomalyDetail(r, "/data", 60.123, b), "disk.usage{/data} = 60.12 (baseline mean 42, expected 33.26 to 50.74, sensitivity 2.5)"; got != want {
		t.Fatalf("detail = %q\n  want %q", got, want)
	}
}

// The facts carry the numbers of the detail text, rounded the same way, so
// that the panel can phrase it in the reader's language (D38).
func TestAnomalyFacts(t *testing.T) {
	b := baseline.Baseline{Mean: 42, Sigma: 3.4960294939, N: 10}
	cases := []struct {
		r     store.AlertRule
		label string
		want  string
	}{
		{store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: 3, DurationSec: 900}, "",
			`{"metric":"cpu.usage","op":">","duration_sec":900,"sensitivity":3,"mean":42,"lo":31.51,"hi":52.49}`},
		{store.AlertRule{Metric: "disk.usage", Op: "<", Threshold: 2.5, DirectionBoth: true}, "/data",
			`{"metric":"disk.usage","label":"/data","op":"<","direction_both":true,"sensitivity":2.5,"mean":42,"lo":33.26,"hi":50.74}`},
		// A zero mean and a zero low end are facts too, not absent fields.
		{store.AlertRule{Metric: "swap.used", Op: ">", Threshold: 1}, "",
			`{"metric":"swap.used","op":">","sensitivity":1,"mean":0,"lo":0,"hi":0}`},
	}
	for i, c := range cases {
		bb := b
		if c.r.Metric == "swap.used" {
			bb = baseline.Baseline{N: 12}
		}
		if got := encodeFacts(anomalyFacts(&c.r, c.label, bb)); got != c.want {
			t.Errorf("case %d:\n got %s\nwant %s", i, got, c.want)
		}
	}
}

// Decision P5-k: the noise floor of each unit class, and the class of every
// metric in the catalog.
func TestAnomalyNoiseFloors(t *testing.T) {
	want := map[unitClass]float64{
		unitPercent: 2, unitBytes: 64 << 20, unitBytesPerSec: 128 << 10, unitLoad: 0.5, unitCount: 1,
		unitMillis: 5, unitSeconds: 60, unitCelsius: 2, unitWatts: 5, unitRPM: 100, unitDays: 1,
		unitState: 1, unitOther: 1,
	}
	if !reflect.DeepEqual(anomalyNoiseFloors, want) {
		t.Fatalf("noise floors = %v\n want %v", anomalyNoiseFloors, want)
	}
	catalog := append(append([]string{}, metrics.All()...), metrics.Router()...)
	catalog = append(catalog,
		metrics.TrafficUsed, metrics.TrafficQuotaPct, metrics.TrafficDaysLeft,
		metrics.TempCelsius, metrics.FanRPM, metrics.GPUUsage, metrics.GPUMemUsed, metrics.GPUMemTotal,
		metrics.GPUTemp, metrics.GPUPower, metrics.SmartHealth, metrics.SmartTemp, metrics.SmartPowerOnHours,
		metrics.SmartReallocated, metrics.SmartPending, metrics.SmartWearPct, metrics.SmartMediaErrors,
		metrics.PoolHealth, metrics.PoolUsed, metrics.PoolTotal, metrics.ContainerState, metrics.ContainerCPU,
		metrics.ContainerMem, metrics.ContainerMemLimit, metrics.ContainerRxBps, metrics.ContainerTxBps,
		metrics.ContainerRestarts, metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent,
		metrics.SvcFailed, metrics.PkgUpdates)
	for _, m := range catalog {
		if _, ok := metricUnits[m]; !ok {
			t.Errorf("metric %q has no unit class", m)
		}
		if metrics.IsPercent(m) && metricUnits[m] != unitPercent {
			t.Errorf("percentage metric %q is not in the percent class", m)
		}
	}
	if len(metricUnits) != len(catalog) {
		t.Errorf("metricUnits has %d entries, the catalog %d", len(metricUnits), len(catalog))
	}
	spot := map[string]float64{
		"load.1": 0.5, "swap.used": 64 << 20, "net.rx_bps": 128 << 10, "svc.failed": 1, "wan.latency_ms": 5,
		"temp.celsius": 2, "cpu.usage": 2, "gpu.usage": 2, "wan.up": 1, "custom.thing": 1,
	}
	for m, f := range spot {
		if got := anomalyNoiseFloor(m); got != f {
			t.Errorf("anomalyNoiseFloor(%q) = %v, want %v", m, got, f)
		}
	}

	// The floor only ever raises sigma.
	if b := anomalySigma(baseline.Baseline{Mean: 0.02, Sigma: 0.001, N: 12}, "load.1"); b.Sigma != 0.5 || b.Mean != 0.02 {
		t.Errorf("near-zero load: %+v, want sigma 0.5", b)
	}
	if b := anomalySigma(baseline.Baseline{Mean: 3, Sigma: 0.8, N: 12}, "load.1"); b.Sigma != 0.8 {
		t.Errorf("busy load: %+v, want sigma 0.8 unchanged", b)
	}
	if b := anomalySigma(baseline.Baseline{Mean: 0, Sigma: math.NaN(), N: 12}, "svc.failed"); b.Sigma != 1 {
		t.Errorf("NaN sigma: %+v, want the floor", b)
	}
	// A deviation of the floor itself never breaches, at the lowest sensitivity either.
	b := anomalySigma(baseline.Baseline{N: 12}, "swap.used")
	if breach, _ := anomalyVerdict(64<<20, b, 1, ">", true); breach {
		t.Error("a deviation of exactly the floor breached at sensitivity 1")
	}
	if breach, _ := anomalyVerdict(-(64 << 20), b, 1, ">", true); breach {
		t.Error("a negative deviation of exactly the floor breached at sensitivity 1")
	}
}

const (
	anomT0       = int64(1_800_230_400_000) // Monday 2027-01-18 00:00:00 UTC
	anomMinMS    = int64(60_000)
	anomHourMS   = int64(3_600_000)
	anomWeekMin  = 7 * 1440
	anomWeekHour = 7 * 24
	// Wednesday 10:00 of the fifth week, as a minute index.
	anomStep = 4*anomWeekMin + 2*1440 + 600
)

// anomNoise is deterministic noise in {-2, ..., 2}: a splitmix64 hash of
// idx. Unlike (idx*7919)%5-2, which takes each value once in every five
// consecutive minutes, it does not cancel over the 5-minute current value or
// the hourly averages, so the curve is really noisy.
func anomNoise(idx int) float64 {
	z := uint64(idx+1) * 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return float64(int(z%5) - 2)
}

// anomSynth is the synthetic CPU curve: a daily sine wave whose amplitude is
// halved at weekends, plus deterministic noise in [-2, 2].
func anomSynth(idx int) float64 {
	amp := 30.0
	if (idx/1440)%7 >= 5 {
		amp = 15
	}
	return 40 + amp*math.Sin(2*math.Pi*float64(idx%1440)/1440) + anomNoise(idx)
}

// The noise must survive the averaging the anomaly rule does, or the
// acceptance tests below would only show a noiseless curve.
func TestAnomNoiseDoesNotCancel(t *testing.T) {
	for _, w := range []int{5, 60} {
		zero, n := 0, 0
		for start := 0; start+w <= 5*anomWeekMin; start += w {
			var sum float64
			for i := start; i < start+w; i++ {
				sum += anomNoise(i)
			}
			if sum == 0 {
				zero++
			}
			n++
		}
		if zero*4 > n {
			t.Errorf("%d of %d %d-minute windows have a noise sum of 0", zero, n, w)
		}
	}
}

type anomEnv struct {
	*engEnv
	dev   int64
	curve func(idx int) float64      // the undisturbed series; anomSynth by default
	extra map[string]map[int]float64 // label -> minute index -> value added to the curve
}

func newAnomEnv(t *testing.T) *anomEnv {
	t.Helper()
	e := newEngEnv(t)
	return &anomEnv{engEnv: e, dev: e.device("web-1", ""), curve: anomSynth, extra: map[string]map[int]float64{}}
}

// bump adds delta to the minutes [from, to) of one label.
func (a *anomEnv) bump(label string, from, to int, delta float64) {
	if a.extra[label] == nil {
		a.extra[label] = map[int]float64{}
	}
	for i := from; i < to; i++ {
		a.extra[label][i] += delta
	}
}

func (a *anomEnv) value(label string, idx int) float64 { return a.curve(idx) + a.extra[label][idx] }

// load registers the series through the normal sample path (so the in-memory
// label cache knows it), then writes hourly rows for the hours
// [fromHour, toHour) and per-minute rows for the minutes [fromMin, toMin),
// all counted from anomT0. Call bump before load.
func (a *anomEnv) load(metric, label string, fromHour, toHour, fromMin, toMin int) {
	a.t.Helper()
	a.sample(a.dev, metric, label, 0)
	var sid int64
	if err := a.st.Reader().QueryRow(`SELECT id FROM series WHERE device_id=? AND metric=? AND label=?`,
		a.dev, metric, label).Scan(&sid); err != nil {
		a.t.Fatalf("series id: %v", err)
	}
	err := a.st.Write(context.Background(), func(tx *sql.Tx) error {
		for h := fromHour; h < toHour; h++ {
			var sum, peak float64
			for i := 0; i < 60; i++ {
				v := a.value(label, h*60+i)
				sum += v
				if i == 0 || v > peak {
					peak = v
				}
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO samples_1h(series_id, ts, avg, max, n) VALUES(?,?,?,?,60)`,
				sid, anomT0+int64(h)*anomHourMS, sum/60, peak); err != nil {
				return err
			}
		}
		for m := fromMin; m < toMin; m++ {
			v := a.value(label, m)
			if _, err := tx.Exec(`INSERT OR REPLACE INTO samples_1m(series_id, ts, avg, max, n) VALUES(?,?,?,?,2)`,
				sid, anomT0+int64(m)*anomMinMS, v, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.t.Fatalf("load: %v", err)
	}
}

// goTo moves the fake clock to the start of minute idx (never backwards).
func (a *anomEnv) goTo(idx int) {
	a.t.Helper()
	d := time.UnixMilli(anomT0 + int64(idx)*anomMinMS).Sub(a.clk.Now())
	if d < 0 {
		a.t.Fatalf("goTo(%d) would move the clock backwards", idx)
	}
	if d > 0 {
		a.clk.Advance(d)
	}
}

// run ticks once per minute over [from, to) and returns, relative to origin,
// the minute of the first "fired" and of the first "resolved" notification
// (-1 if none) plus every notification event in order.
func (a *anomEnv) run(from, to, origin int) (firedAt, resolvedAt int, events []string) {
	a.t.Helper()
	firedAt, resolvedAt = -1, -1
	for m := from; m < to; m++ {
		a.goTo(m)
		a.tick()
		for _, s := range a.out.take() {
			events = append(events, s.Msg.Event)
			if s.Msg.Event == "fired" && firedAt < 0 {
				firedAt = m - origin
			}
			if s.Msg.Event == "resolved" && resolvedAt < 0 {
				resolvedAt = m - origin
			}
		}
	}
	return firedAt, resolvedAt, events
}

// pendingAt returns the first minute (relative to origin) over [from, to)
// at which some state was pending, ticking once per minute, or -1.
func (a *anomEnv) pendingAt(from, to, origin int) int {
	a.t.Helper()
	for m := from; m < to; m++ {
		a.goTo(m)
		a.tick()
		for _, s := range a.eng.states {
			if s.phase == phasePending {
				return m - origin
			}
		}
	}
	return -1
}

// Acceptance 3: a series with a clear day/night cycle and real noise raises
// nothing for a week, with both sides watched.
func TestAnomalyNoFalsePositivesOverAWeek(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Threshold: 3, DurationSec: 900, DirectionBoth: true})
	a.load("cpu.usage", "", 0, 4*anomWeekHour, 4*anomWeekMin-10, 5*anomWeekMin)

	for m := 4 * anomWeekMin; m < 5*anomWeekMin; m += 5 {
		a.goTo(m)
		a.tick()
		if len(a.eng.states) != 0 {
			t.Fatalf("minute %d of week 5: the series left the baseline band (states: %d)", m-4*anomWeekMin, len(a.eng.states))
		}
	}
	if n := len(a.all()); n != 0 {
		t.Fatalf("%d alerts over a normal week, want 0", n)
	}
	if sent := a.out.take(); len(sent) != 0 {
		t.Fatalf("notifications over a normal week: %+v", sent)
	}
	if a.eng.base == nil || a.eng.base.Len() != 1 {
		t.Fatal("the baseline cache was never used: the test proved nothing")
	}
}

// The minutes, after the step began, at which the step test's state machine
// moves: deterministic for the curve and noise above. The pending state
// starts once the 5-minute window holds enough of the step, fires
// duration_sec (15 minutes) later and resolves once the window holds at most
// one minute of the 40-minute step. A band too narrow or too wide moves them.
const (
	anomStepPending  = 2
	anomStepFired    = anomStepPending + 15
	anomStepResolved = 44
)

// Acceptance 3: an injected step fires after duration_sec and recovers.
func TestAnomalyStepFiresAndRecovers(t *testing.T) {
	a := newAnomEnv(t)
	ruleID := a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+40, 40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	if p := a.pendingAt(anomStep-10, anomStep+10, anomStep); p != anomStepPending {
		t.Fatalf("pending %d minutes after the step began, want %d", p, anomStepPending)
	}
	firedAt, resolvedAt, events := a.run(anomStep+anomStepPending+1, anomStep+70, anomStep)
	if !reflect.DeepEqual(events, []string{"fired", "resolved"}) {
		t.Fatalf("notifications = %v, want [fired resolved]", events)
	}
	if firedAt != anomStepFired {
		t.Fatalf("fired %d minutes after the step began, want %d (duration_sec is 900)", firedAt, anomStepFired)
	}
	if resolvedAt != anomStepResolved {
		t.Fatalf("resolved %d minutes after the step began, want %d (the step lasts 40 minutes)", resolvedAt, anomStepResolved)
	}

	all := a.all()
	if len(all) != 1 {
		t.Fatalf("%d alert rows, want 1", len(all))
	}
	al := all[0]
	if al.Kind != "anomaly" || al.RuleID == nil || *al.RuleID != ruleID || al.DeviceID != a.dev ||
		al.Key != fmt.Sprintf("rule:%d:dev:%d:", ruleID, a.dev) || al.Title != "CPU anomaly: web-1" ||
		al.Severity != "warning" || al.Value == nil || *al.Value < 80 || al.ResolvedAt == nil {
		t.Fatalf("unexpected alert row: %+v", al)
	}
	detail := regexp.MustCompile(`^cpu\.usage = \d+(\.\d+)? \(baseline mean \d+(\.\d+)?, expected \d+(\.\d+)? to \d+(\.\d+)?, sensitivity 3\)$`)
	if !detail.MatchString(al.Detail) {
		t.Fatalf("detail %q does not state the current value, the baseline mean and the range", al.Detail)
	}
	facts := regexp.MustCompile(`^\{"metric":"cpu\.usage","op":">","duration_sec":900,"sensitivity":3,"mean":[0-9.]+,"lo":[0-9.]+,"hi":[0-9.]+\}$`)
	if !facts.MatchString(al.Facts) {
		t.Fatalf("facts %q", al.Facts)
	}
}

// Acceptance 3 with both sides watched: a step up and a step down each go
// pending, fire after duration_sec and recover. The step down leaves the
// band a minute later than the step up: at Wednesday 10:00 the daily curve
// is still rising, so the current value lags above the baseline mean.
func TestAnomalyBothDirectionsStepFiresAndRecovers(t *testing.T) {
	cases := []struct {
		delta                    float64
		pending, fired, resolved int
	}{
		{40, anomStepPending, anomStepFired, anomStepResolved},
		{-40, anomStepPending + 1, anomStepFired + 1, anomStepResolved},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.delta), func(t *testing.T) {
			a := newAnomEnv(t)
			a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
				Op: ">", Threshold: 3, DurationSec: 900, DirectionBoth: true})
			a.bump("", anomStep, anomStep+40, c.delta)
			a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

			if p := a.pendingAt(anomStep-10, anomStep+10, anomStep); p != c.pending {
				t.Fatalf("pending %d minutes after the step began, want %d", p, c.pending)
			}
			firedAt, resolvedAt, events := a.run(anomStep+c.pending+1, anomStep+70, anomStep)
			if !reflect.DeepEqual(events, []string{"fired", "resolved"}) {
				t.Fatalf("notifications = %v, want [fired resolved]", events)
			}
			if firedAt != c.fired || resolvedAt != c.resolved {
				t.Fatalf("fired at %d and resolved at %d, want %d and %d", firedAt, resolvedAt, c.fired, c.resolved)
			}
			al := a.all()
			if len(al) != 1 || al[0].Value == nil || (c.delta > 0) != (*al[0].Value > 40) ||
				!strings.Contains(al[0].Facts, `"direction_both":true`) {
				t.Fatalf("alert rows %+v", al)
			}
		})
	}
}

// Decision P5-q: at sensitivity 1 with both sides watched, a step fires and
// resolves once it is over. A recovery band of T-1 = 0 sigma would have kept
// the alert firing for good.
func TestAnomalySensitivityOneBothSidesResolves(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Op: ">", Threshold: 1, DurationSec: 900, DirectionBoth: true})
	a.bump("", anomStep, anomStep+40, 40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	firedAt, resolvedAt, events := a.run(anomStep-10, anomStep+90, anomStep)
	if len(events) < 2 || events[0] != "fired" || events[len(events)-1] != "resolved" || firedAt < 0 || resolvedAt <= 40 {
		t.Fatalf("notifications = %v (fired at %d, resolved at %d), want fired during and resolved after the step",
			events, firedAt, resolvedAt)
	}
	if len(a.eng.states) != 0 {
		t.Fatalf("%d states left after the step, want none", len(a.eng.states))
	}
	for _, al := range a.all() {
		if al.ResolvedAt == nil {
			t.Fatalf("alert %d is still firing", al.ID)
		}
	}
}

// A spike shorter than duration_sec goes pending and is dropped again.
func TestAnomalyShortSpikeDoesNotFire(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+3, 60)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+60)

	sawPending := false
	for m := anomStep - 10; m < anomStep+30; m++ {
		a.goTo(m)
		a.tick()
		for _, s := range a.eng.states {
			if s.phase == phasePending {
				sawPending = true
			}
		}
	}
	if !sawPending {
		t.Fatal("the spike never entered pending")
	}
	if len(a.eng.states) != 0 || len(a.all()) != 0 || len(a.out.take()) != 0 {
		t.Fatal("a 3-minute spike must not produce an alert with duration_sec = 900")
	}
}

// op selects the watched side; two rules of the same level are independent.
func TestAnomalyDirection(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU high", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3, DurationSec: 900})
	low := a.rule(store.AlertRule{Name: "CPU low", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: "<", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+40, -40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	_, _, events := a.run(anomStep-10, anomStep+70, anomStep)
	if !reflect.DeepEqual(events, []string{"fired", "resolved"}) {
		t.Fatalf("notifications = %v, want one fired and one resolved", events)
	}
	all := a.all()
	if len(all) != 1 || all[0].RuleID == nil || *all[0].RuleID != low || all[0].Title != "CPU low: web-1" {
		t.Fatalf("want exactly one alert of the low-side rule, got %+v", all)
	}
}

// An anomaly rule and a metric rule on the same metric do not override each
// other, even when the metric rule is more specific (effectiveRules groups by
// kind and metric).
func TestAnomalyCoexistsWithMetricRule(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU high", Kind: "metric", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 1000,
		ScopeType: "device", ScopeValue: fmt.Sprint(a.dev)})
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+40, 40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	firedAt, _, events := a.run(anomStep-10, anomStep+25, anomStep)
	if firedAt != anomStepFired || !reflect.DeepEqual(events, []string{"fired"}) {
		t.Fatalf("fired at %d with %v, want the anomaly rule to fire at %d", firedAt, events, anomStepFired)
	}
}

// With fewer than six baseline samples the series is not judged.
func TestAnomalyNeedsHistory(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+40, 40)
	a.load("cpu.usage", "", 3*anomWeekHour, 4*anomWeekHour, anomStep-30, anomStep+90) // one week of history: 3 samples

	_, _, events := a.run(anomStep-10, anomStep+70, anomStep)
	if len(events) != 0 || len(a.all()) != 0 || len(a.eng.states) != 0 {
		t.Fatalf("a series with one week of history was judged: events %v", events)
	}
}

// Without per-minute data a firing alert neither resolves nor is swept away.
func TestAnomalyNoDataKeepsFiring(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+60, 40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+25) // the device stops reporting at +25

	firedAt, _, events := a.run(anomStep-10, anomStep+50, anomStep)
	if firedAt != anomStepFired || !reflect.DeepEqual(events, []string{"fired"}) {
		t.Fatalf("fired at %d with notifications %v, want fired once at %d", firedAt, events, anomStepFired)
	}
	if len(a.firing()) != 1 {
		t.Fatal("the alert was resolved although there was no data")
	}
}

// label "*" evaluates every label of the metric on its own.
func TestAnomalyWildcardLabel(t *testing.T) {
	a := newAnomEnv(t)
	ruleID := a.rule(store.AlertRule{Name: "Disk anomaly", Kind: "anomaly", Metric: "disk.usage", Label: "*", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("/data", anomStep, anomStep+40, 40)
	a.load("disk.usage", "/", 0, 4*anomWeekHour, anomStep-30, anomStep+30)
	a.load("disk.usage", "/data", 0, 4*anomWeekHour, anomStep-30, anomStep+30)

	a.run(anomStep-10, anomStep+25, anomStep)
	firing := a.firing()
	if len(firing) != 1 || firing[0].Key != fmt.Sprintf("rule:%d:dev:%d:/data", ruleID, a.dev) ||
		firing[0].Title != "Disk anomaly: web-1 (/data)" || !strings.HasPrefix(firing[0].Detail, "disk.usage{/data} = ") {
		t.Fatalf("want one firing alert for /data only, got %+v", firing)
	}
}

// Decision P5-k: a series that sits at zero has a baseline sigma of 0. A
// small rise stays below the noise floor; a large one still fires, and the
// alert recovers once the series is back.
func TestAnomalyNoiseFloorAtZero(t *testing.T) {
	a := newAnomEnv(t)
	a.curve = func(int) float64 { return 0 } // an idle machine: load.1 is 0 throughout its history
	a.rule(store.AlertRule{Name: "Load anomaly", Kind: "anomaly", Metric: "load.1", Label: "", Op: ">", Threshold: 3})
	a.bump("", anomStep, anomStep+30, 1.2)  // 1.2 < 3 x 0.5: noise
	a.bump("", anomStep+60, anomStep+90, 2) // 2 > 3 x 0.5: anomalous
	a.load("load.1", "", 0, 4*anomWeekHour, anomStep-30, anomStep+120)

	firedAt, resolvedAt, events := a.run(anomStep-10, anomStep+110, anomStep)
	if !reflect.DeepEqual(events, []string{"fired", "resolved"}) {
		t.Fatalf("notifications = %v, want one fired and one resolved for the large rise only", events)
	}
	// Duration 0: fires as soon as the 5-minute mean exceeds 1.5 (4 of 5
	// minutes at 2), resolves once it is at most 2 x 0.5 (2 of 5 minutes).
	if firedAt != 64 || resolvedAt != 93 {
		t.Fatalf("fired at %d and resolved at %d, want 64 and 93", firedAt, resolvedAt)
	}
	if al := a.all(); len(al) != 1 || !strings.HasSuffix(al[0].Detail, "(baseline mean 0, expected -1.5 to 1.5, sensitivity 3)") {
		t.Fatalf("alert rows %+v", al)
	}
}

// A rule deleted and recreated with the same id is a new rule: the deleted
// rule's anomaly state is dropped without a notification and the new rule
// starts from ok (preflight A6).
func TestAnomalyReusedRuleIDDoesNotInheritState(t *testing.T) {
	a := newAnomEnv(t)
	a.goTo(anomStep - 10)
	ruleID := a.rule(store.AlertRule{Name: "Old anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3,
		DurationSec: 900, CreatedAt: a.clk.Now().UnixMilli()})
	a.bump("", anomStep, anomStep+60, 40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	firedAt, _, _ := a.run(anomStep-10, anomStep+20, anomStep)
	old := a.firing()
	if firedAt != anomStepFired || len(old) != 1 {
		t.Fatalf("setup: fired at %d, firing %+v", firedAt, old)
	}

	a.goTo(anomStep + 20)
	if err := a.st.DeleteAlertRule(context.Background(), ruleID); err != nil {
		t.Fatal(err)
	}
	again := a.rule(store.AlertRule{Name: "New anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3,
		DurationSec: 900, CreatedAt: a.clk.Now().UnixMilli()})
	if again != ruleID {
		t.Fatalf("recreated rule got id %d, want the reused id %d", again, ruleID)
	}
	a.tick()
	key := fmt.Sprintf("rule:%d:dev:%d:", ruleID, a.dev)
	if s := a.eng.states[key]; s == nil || s.phase != phasePending {
		t.Fatalf("state after the reuse: %+v, want a new pending state", s)
	}
	if sent := a.out.take(); len(sent) != 0 {
		t.Fatalf("sent %v, want nothing for the deleted rule's alert", eventsOf(sent))
	}
	firedAt, _, events := a.run(anomStep+21, anomStep+40, anomStep)
	if firedAt != 35 || !reflect.DeepEqual(events, []string{"fired"}) {
		t.Fatalf("new rule fired at %d with %v, want one [fired] at 35", firedAt, events)
	}
	firing := a.firing()
	if len(firing) != 1 || firing[0].ID == old[0].ID || firing[0].Title != "New anomaly: web-1" {
		t.Fatalf("firing %+v, want one new row titled by the new rule (old row %d)", firing, old[0].ID)
	}
}

// lockCheck wraps the engine's anomaly reads and records whether one ever ran
// while the engine lock was held.
type lockCheck struct {
	eng                  *Engine
	st                   *store.Store
	hourly, minute, held atomic.Int32
}

func (l *lockCheck) check() {
	if !l.eng.mu.TryLock() {
		l.held.Add(1)
		return
	}
	l.eng.mu.Unlock()
}

func (l *lockCheck) HourlyAvgAt(ctx context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error) {
	l.hourly.Add(1)
	l.check()
	return l.st.HourlyAvgAt(ctx, deviceID, metric, label, tss)
}

func (l *lockCheck) MinuteAvgs(ctx context.Context, deviceID int64, metric, label string, fromMS, toMS int64) ([]float64, error) {
	l.minute.Add(1)
	l.check()
	return l.st.MinuteAvgs(ctx, deviceID, metric, label, fromMS, toMS)
}

// C6: the SQLite reads of anomaly rules happen before the evaluation takes
// the engine lock, so they cannot hold up the API calls that need it.
func TestAnomalyReadsOutsideTheEngineLock(t *testing.T) {
	a := newAnomEnv(t)
	l := &lockCheck{eng: a.eng, st: a.st}
	a.eng.base = baseline.NewCache(l, metrics.IsPercent)
	a.eng.minuteAvgs = l.MinuteAvgs
	a.rule(store.AlertRule{Name: "Disk anomaly", Kind: "anomaly", Metric: "disk.usage", Label: "*", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("/data", anomStep, anomStep+40, 40)
	a.load("disk.usage", "/", 0, 4*anomWeekHour, anomStep-30, anomStep+30)
	a.load("disk.usage", "/data", 0, 4*anomWeekHour, anomStep-30, anomStep+30)

	firedAt, _, _ := a.run(anomStep-10, anomStep+25, anomStep)
	if firedAt != anomStepFired {
		t.Fatalf("fired at %d, want %d", firedAt, anomStepFired)
	}
	// Each read is counted on its own, so that a read bypassing one of the
	// wrapped paths cannot hide behind the other's calls.
	if l.hourly.Load() == 0 || l.minute.Load() == 0 {
		t.Fatalf("wrapped reads: %d HourlyAvgAt, %d MinuteAvgs; want both > 0", l.hourly.Load(), l.minute.Load())
	}
	if l.held.Load() != 0 {
		t.Fatalf("%d of %d anomaly reads ran under the engine lock", l.held.Load(), l.hourly.Load()+l.minute.Load())
	}
}

// A persistent read failure is logged as one line per cycle, with the number
// of failed series, and at most once per anomalyErrLogEvery while it lasts
// (like a failing rule read). After a good cycle the next failure is logged
// right away.
func TestAnomalyReadErrorsAreThrottled(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "Disk anomaly", Kind: "anomaly", Metric: "disk.usage", Label: "*", Op: ">", Threshold: 3, DurationSec: 900})
	a.load("disk.usage", "/", 0, 4*anomWeekHour, anomStep-30, anomStep+30)
	a.load("disk.usage", "/data", 0, 4*anomWeekHour, anomStep-30, anomStep+30)
	fail := true
	a.eng.minuteAvgs = func(ctx context.Context, deviceID int64, metric, label string, fromMS, toMS int64) ([]float64, error) {
		if fail {
			return nil, errors.New("disk I/O error")
		}
		return a.st.MinuteAvgs(ctx, deviceID, metric, label, fromMS, toMS)
	}
	lines := func() int { return strings.Count(logs.String(), "reading anomaly") }

	a.goTo(anomStep)
	for i := 0; i < 6; i++ { // one minute of cycles
		a.tick()
		a.clk.Advance(evalInterval)
	}
	if n := lines(); n != 1 || !strings.Contains(logs.String(), "series=2") {
		t.Fatalf("%d log lines in one minute of failures, want 1 naming 2 series:\n%s", n, logs.String())
	}
	a.tick() // anomalyErrLogEvery has passed
	if n := lines(); n != 2 {
		t.Fatalf("%d log lines after anomalyErrLogEvery, want 2", n)
	}

	fail = false
	a.clk.Advance(evalInterval)
	a.tick()
	fail = true
	a.clk.Advance(evalInterval)
	a.tick()
	if n := lines(); n != 3 {
		t.Fatalf("%d log lines, want the failure after a good cycle logged right away", n)
	}
}
