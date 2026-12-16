package baseline

import (
	"context"
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestSlotTimes(t *testing.T) {
	// 2027-03-10 14:25:30 UTC; the hour bucket starts at 14:00:00.
	const now = int64(1_804_688_730_000)
	const h = int64(1_804_687_200_000)
	if now-now%HourMS != h {
		t.Fatal("test constant h is not the hour bucket of now")
	}
	want := []int64{
		h - 4*WeekMS - HourMS, h - 4*WeekMS, h - 4*WeekMS + HourMS,
		h - 3*WeekMS - HourMS, h - 3*WeekMS, h - 3*WeekMS + HourMS,
		h - 2*WeekMS - HourMS, h - 2*WeekMS, h - 2*WeekMS + HourMS,
		h - 1*WeekMS - HourMS, h - 1*WeekMS, h - 1*WeekMS + HourMS,
	}
	if got := SlotTimes(now); !reflect.DeepEqual(got, want) {
		t.Fatalf("SlotTimes = %v\nwant %v", got, want)
	}
	if got := SlotTimes(h); !reflect.DeepEqual(got, want) {
		t.Fatal("SlotTimes must not depend on the position inside the hour")
	}
}

func TestComputeWorkedExample(t *testing.T) {
	// The example worked by hand in the plan: 10 of the 12 slots have data.
	b, ok := Compute([]float64{43, 47, 36, 40, 44, 40, 44, 38, 42, 46}, true)
	if !ok || b.N != 10 || b.Mean != 42 || !near(b.Sigma, 3.4960295) {
		t.Fatalf("baseline = %+v ok=%v, want mean 42 sigma 3.4960295 n 10", b, ok)
	}
	lo, hi := b.Band(3)
	if !near(lo, 31.5119115) || !near(hi, 52.4880885) {
		t.Fatalf("Band(3) = [%v, %v], want [31.5119115, 52.4880885]", lo, hi)
	}
	lo, hi = b.Band(2)
	if !near(lo, 35.0079410) || !near(hi, 48.9920590) {
		t.Fatalf("Band(2) = [%v, %v], want [35.0079410, 48.9920590]", lo, hi)
	}
}

func TestComputeFloors(t *testing.T) {
	flat := []float64{50, 50, 51, 49, 50, 50} // sample stddev 0.6324555
	if b, ok := Compute(flat, true); !ok || b.Mean != 50 || b.Sigma != 2.5 {
		t.Fatalf("relative floor: %+v ok=%v, want sigma 2.5 (5%% of the mean)", b, ok)
	}
	low := []float64{10, 10, 11, 9, 10, 10} // 5% of the mean is 0.5
	if b, _ := Compute(low, true); b.Sigma != 2 {
		t.Fatalf("percent floor: sigma = %v, want 2", b.Sigma)
	}
	if b, _ := Compute(low, false); !near(b.Sigma, 0.6324555) {
		t.Fatalf("non-percent metric: sigma = %v, want the sample stddev 0.6324555", b.Sigma)
	}
	zeros := []float64{0, 0, 0, 0, 0, 0}
	if b, ok := Compute(zeros, false); !ok || b.Mean != 0 || b.Sigma != 0 {
		t.Fatalf("all-zero non-percent series: %+v ok=%v, want sigma 0", b, ok)
	}
	negative := []float64{-40, -40, -40, -40, -40, -40} // the relative floor uses |mean|
	if b, _ := Compute(negative, false); b.Sigma != 2 {
		t.Fatalf("negative mean: sigma = %v, want 2", b.Sigma)
	}
}

func TestComputeNeedsSixSamples(t *testing.T) {
	if b, ok := Compute([]float64{1, 2, 3, 4, 5}, true); ok || b.N != 5 {
		t.Fatalf("five samples: %+v ok=%v, want not ok", b, ok)
	}
	if _, ok := Compute([]float64{1, 2, 3, 4, 5, 6}, true); !ok {
		t.Fatal("six samples must be enough")
	}
	if _, ok := Compute(nil, true); ok {
		t.Fatal("no samples must not be ok")
	}
}

type fakeSource struct {
	values map[string][]float64
	calls  []string
	slots  [][]int64
	err    error
}

func (f *fakeSource) HourlyAvgAt(_ context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error) {
	f.calls = append(f.calls, metric+"{"+label+"}")
	f.slots = append(f.slots, tss)
	if f.err != nil {
		return nil, f.err
	}
	return f.values[metric+"{"+label+"}"], nil
}

func TestCacheComputesOncePerHour(t *testing.T) {
	src := &fakeSource{values: map[string][]float64{
		"cpu.usage{}":   {43, 47, 36, 40, 44, 40, 44, 38, 42, 46},
		"disk.usage{/}": {1, 2, 3},
	}}
	c := NewCache(src, func(metric string) bool { return metric == "cpu.usage" })
	ctx := context.Background()
	const h = int64(1_804_687_200_000)

	for i := 0; i < 3; i++ {
		b, ok, err := c.Get(ctx, 1, "cpu.usage", "", h+int64(i)*60_000)
		if err != nil || !ok || b.Mean != 42 || !near(b.Sigma, 3.4960295) {
			t.Fatalf("Get #%d = %+v %v %v", i, b, ok, err)
		}
	}
	// Too little history is cached for the hour as well.
	for i := 0; i < 2; i++ {
		if _, ok, err := c.Get(ctx, 1, "disk.usage", "/", h+1); ok || err != nil {
			t.Fatalf("short history: ok=%v err=%v", ok, err)
		}
	}
	if !reflect.DeepEqual(src.calls, []string{"cpu.usage{}", "disk.usage{/}"}) {
		t.Fatalf("source calls = %v, want one per series", src.calls)
	}
	if !reflect.DeepEqual(src.slots[0], SlotTimes(h)) {
		t.Fatal("the cache did not ask for SlotTimes(now)")
	}
	if c.Len() != 2 {
		t.Fatalf("Len = %d, want 2", c.Len())
	}

	// A new hour drops everything and recomputes with the new slots.
	b, ok, err := c.Get(ctx, 1, "cpu.usage", "", h+HourMS)
	if err != nil || !ok || b.Mean != 42 {
		t.Fatalf("next hour: %+v %v %v", b, ok, err)
	}
	if len(src.calls) != 3 || !reflect.DeepEqual(src.slots[2], SlotTimes(h+HourMS)) || c.Len() != 1 {
		t.Fatalf("next hour: calls=%v len=%d", src.calls, c.Len())
	}
}

func TestCacheDoesNotCacheErrors(t *testing.T) {
	src := &fakeSource{err: errors.New("database is locked")}
	c := NewCache(src, func(string) bool { return false })
	if _, _, err := c.Get(context.Background(), 1, "load.1", "", 1_804_687_200_000); err == nil {
		t.Fatal("error swallowed")
	}
	src.err = nil
	src.values = map[string][]float64{"load.1{}": {1, 1, 1, 1, 1, 1}}
	if b, ok, err := c.Get(context.Background(), 1, "load.1", "", 1_804_687_200_000); err != nil || !ok || b.Mean != 1 {
		t.Fatalf("after the error cleared: %+v %v %v", b, ok, err)
	}
}

// A caller still evaluating an earlier hour (e.g. a slow request racing the
// hour boundary) gets that hour's baseline but must not throw away the cache
// of the newer hour, and its result is not cached.
func TestCacheOlderHourDoesNotResetTheCache(t *testing.T) {
	src := &fakeSource{values: map[string][]float64{"load.1{}": {1, 1, 1, 1, 1, 1}}}
	c := NewCache(src, nil) // nil: no metric is a percentage
	ctx := context.Background()
	const h = int64(1_804_687_200_000)

	if _, ok, err := c.Get(ctx, 1, "load.1", "", h+HourMS); err != nil || !ok {
		t.Fatalf("current hour: ok=%v err=%v", ok, err)
	}
	for i := 0; i < 2; i++ {
		if b, ok, err := c.Get(ctx, 1, "load.1", "", h+5); err != nil || !ok || b.Mean != 1 || b.Sigma != 0.05 {
			t.Fatalf("older hour: %+v ok=%v err=%v", b, ok, err)
		}
	}
	if _, _, err := c.Get(ctx, 1, "load.1", "", h+HourMS+1); err != nil {
		t.Fatal(err)
	}
	if len(src.calls) != 3 || !reflect.DeepEqual(src.slots[1], SlotTimes(h)) || c.Len() != 1 {
		t.Fatalf("calls=%v len=%d, want the newer hour still cached", src.calls, c.Len())
	}

	// A clock set back by more than an hour is no boundary race: the cache
	// starts over at the earlier hour and is used again.
	back := h - 2*HourMS // three hours before the cached hour
	for i := 0; i < 3; i++ {
		if b, ok, err := c.Get(ctx, 1, "load.1", "", back+int64(i)); err != nil || !ok || b.Mean != 1 {
			t.Fatalf("after the clock was set back: %+v ok=%v err=%v", b, ok, err)
		}
	}
	if len(src.calls) != 4 || !reflect.DeepEqual(src.slots[3], SlotTimes(back)) || c.Len() != 1 {
		t.Fatalf("calls=%v len=%d, want one query for the earlier hour, then cached", src.calls, c.Len())
	}
	// And forward again: the hour after it is a new hour as usual.
	if _, _, err := c.Get(ctx, 1, "load.1", "", h+HourMS); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Get(ctx, 1, "load.1", "", h+HourMS); err != nil {
		t.Fatal(err)
	}
	if len(src.calls) != 5 || c.Len() != 1 {
		t.Fatalf("calls=%v len=%d, want one more query", src.calls, c.Len())
	}
}

// hourSource answers with values that identify the series and the hour asked
// for, so a baseline served from the wrong cache entry is detected.
type hourSource struct {
	mu    sync.Mutex
	calls int
}

func (s *hourSource) HourlyAvgAt(_ context.Context, deviceID int64, _, _ string, tss []int64) ([]float64, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	v := hourSourceValue(deviceID, tss[len(tss)-1]+WeekMS-HourMS)
	return []float64{v, v, v, v, v, v}, nil
}

func hourSourceValue(deviceID, hour int64) float64 {
	return float64(hour/HourMS) + float64(deviceID)*1e7
}

func TestCacheConcurrentUse(t *testing.T) {
	src := &hourSource{}
	c := NewCache(src, func(string) bool { return false })
	const h = int64(1_804_687_200_000)
	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				dev := int64(1 + (g+i)%4)
				now := h + int64(i/100)*HourMS + int64(g*1000+i)
				b, ok, err := c.Get(context.Background(), dev, "load.1", "", now)
				want := hourSourceValue(dev, now-now%HourMS)
				if err != nil || !ok || b.Mean != want {
					errs <- "wrong baseline"
					return
				}
				_ = c.Len()
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	if n := c.Len(); n > 4 {
		t.Fatalf("Len = %d, want at most one entry per series", n)
	}
}

// Spec acceptance 3, at the level of the statistics: a CPU series with a clear
// day/night cycle (half the amplitude at weekends) and deterministic noise
// never leaves the band over a whole week, while a load step leaves it within
// minutes and comes back once the step is over. This is the same curve as the
// alert engine's TestAnomalyNoFalsePositivesOverAWeek.

// synthT0 is 2027-01-18 00:00:00 UTC, a Monday.
const synthT0 = int64(1_800_230_400_000)

const synthWeekMin = 7 * 1440

func synthCPU(idx int) float64 {
	amp := 30.0
	if (idx/1440)%7 >= 5 {
		amp = 15
	}
	return 40 + amp*math.Sin(2*math.Pi*float64(idx%1440)/1440) + synthNoise(idx)
}

// synthNoise is deterministic noise in {-2, ..., 2}: a splitmix64 hash of
// idx (the alert engine's anomNoise). The plan's (idx*7919)%5-2 takes each
// value once in every five consecutive minutes, so it cancels exactly in the
// 5-minute current value and in every hourly average; this does not.
func synthNoise(idx int) float64 {
	z := uint64(idx+1) * 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return float64(int(z%5) - 2)
}

// synthSource holds four weeks of hourly averages of synthCPU, starting at synthT0.
type synthSource struct {
	hours map[int64]float64
	calls int
}

func newSynthSource() *synthSource {
	s := &synthSource{hours: map[int64]float64{}}
	for hr := 0; hr < 4*7*24; hr++ {
		var sum float64
		for m := 0; m < 60; m++ {
			sum += synthCPU(hr*60 + m)
		}
		s.hours[synthT0+int64(hr)*HourMS] = sum / 60
	}
	return s
}

func (s *synthSource) HourlyAvgAt(_ context.Context, _ int64, _, _ string, tss []int64) ([]float64, error) {
	s.calls++
	var out []float64
	for _, ts := range tss {
		if v, ok := s.hours[ts]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// current is the mean of the five complete minutes before minute idx.
func current(idx int, extra func(int) float64) float64 {
	var sum float64
	for i := idx - 5; i < idx; i++ {
		sum += synthCPU(i) + extra(i)
	}
	return sum / 5
}

func TestSyntheticWeekStaysInsideTheBand(t *testing.T) {
	src := newSynthSource()
	c := NewCache(src, func(metric string) bool { return metric == "cpu.usage" })
	none := func(int) float64 { return 0 }
	maxZ, maxAt := 0.0, 0
	for idx := 4 * synthWeekMin; idx < 5*synthWeekMin; idx++ {
		now := synthT0 + int64(idx)*60_000
		b, ok, err := c.Get(context.Background(), 1, "cpu.usage", "", now)
		if err != nil || !ok {
			t.Fatalf("minute %d: ok=%v err=%v", idx, ok, err)
		}
		if idx == 4*synthWeekMin && b.N != 11 {
			t.Fatalf("first hour: N = %d, want 11 (the slot before synthT0 has no data)", b.N)
		}
		if z := math.Abs(current(idx, none)-b.Mean) / b.Sigma; z > maxZ {
			maxZ, maxAt = z, idx-4*synthWeekMin
		}
	}
	t.Logf("largest |c - mean| / sigma over the week: %.2f (minute %d of the week)", maxZ, maxAt)
	// Inside even the recovery band of the default sensitivity 3.
	if maxZ >= 2 {
		t.Fatalf("largest deviation %.2f sigma, want < 2: the daily cycle would raise false alarms", maxZ)
	}
	if src.calls != 7*24 {
		t.Fatalf("source calls = %d, want one per hour (%d)", src.calls, 7*24)
	}
}

func TestSyntheticStepLeavesAndReentersTheBand(t *testing.T) {
	// Wednesday 10:00 of the fifth week; the step lasts 40 minutes.
	const start, length = 4*synthWeekMin + 2*1440 + 600, 40
	// The minutes are deterministic for this curve and noise; a band half or
	// one and a quarter times as wide moves them, so they are exact. The step
	// down leaves a minute later: at 10:00 the daily curve is still rising.
	wantOut := map[float64]int{40: 2, -40: 3}
	const wantIn = length + 4 // the window holds one minute of the step
	for _, size := range []float64{40, -40} {
		src := newSynthSource()
		c := NewCache(src, func(string) bool { return true })
		extra := func(i int) float64 {
			if i >= start && i < start+length {
				return size
			}
			return 0
		}
		out, in := -1, -1 // minutes after start: first outside Band(3), first back inside Band(2)
		for k := 0; k <= length+10; k++ {
			now := synthT0 + int64(start+k)*60_000
			b, ok, err := c.Get(context.Background(), 1, "cpu.usage", "", now)
			if err != nil || !ok {
				t.Fatalf("size %v minute %d: ok=%v err=%v", size, k, ok, err)
			}
			cur := current(start+k, extra)
			lo3, hi3 := b.Band(3)
			lo2, hi2 := b.Band(2)
			outside := cur > hi3 || cur < lo3
			if outside && out < 0 {
				out = k
			}
			if k >= 5 && k <= length && !outside {
				t.Fatalf("size %v minute %d: %.2f inside [%.2f, %.2f] while the step fills the window", size, k, cur, lo3, hi3)
			}
			if k > length && in < 0 && cur >= lo2 && cur <= hi2 {
				in = k
			}
		}
		t.Logf("step %+v: leaves Band(3) at minute %d, back inside Band(2) at minute %d", size, out, in)
		if out != wantOut[size] {
			t.Fatalf("step %+v left the band at minute %d, want %d", size, out, wantOut[size])
		}
		if in != wantIn {
			t.Fatalf("step %+v came back at minute %d, want %d", size, in, wantIn)
		}
	}
}
