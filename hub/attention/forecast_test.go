package attention

import (
	"math"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

var testNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

// hourly builds n hourly points ending one hour before nowMS on the line
// that passes through atNow at nowMS with the given slope per day.
// noise is added with alternating sign.
func hourly(n int, nowMS int64, atNow, perDay, noise float64) []store.Point {
	pts := make([]store.Point, n)
	for i := range pts {
		ts := nowMS - int64(n-i)*3_600_000
		v := atNow + perDay*float64(ts-nowMS)/86_400_000
		if i%2 == 0 {
			v += noise
		} else {
			v -= noise
		}
		pts[i] = store.Point{TS: ts, Avg: v, Max: v}
	}
	return pts
}

func TestDaysUntilFull(t *testing.T) {
	nowMS := testNow.UnixMilli()
	sameTS := make([]store.Point, 60)
	for i := range sameTS {
		sameTS[i] = store.Point{TS: nowMS - 3_600_000, Avg: float64(i)}
	}

	cases := []struct {
		name     string
		points   []store.Point
		wantOK   bool
		wantDays float64
		tol      float64
	}{
		{"seven days growing 2 points a day from 90", hourly(168, nowMS, 90, 2, 0), true, 5, 1e-6},
		{"exactly 48 points is enough", hourly(48, nowMS, 97, 1, 0), true, 3, 1e-6},
		{"47 points is not enough", hourly(47, nowMS, 97, 1, 0), false, 0, 0},
		{"no points", nil, false, 0, 0},
		{"flat usage never fills", hourly(168, nowMS, 80, 0, 0), false, 0, 0},
		{"shrinking usage never fills", hourly(168, nowMS, 80, -1, 0), false, 0, 0},
		{"slow growth returns a distant date", hourly(168, nowMS, 50, 1, 0), true, 50, 1e-6},
		{"fitted line already past the limit", hourly(168, nowMS, 101, 0.5, 0), true, 0, 1e-6},
		{"noisy growth stays close to the trend", hourly(168, nowMS, 90, 2, 0.5), true, 5, 0.1},
		{"all points at one timestamp", sameTS, false, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			days, ok := DaysUntilFull(tc.points, nowMS)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (days = %v)", ok, tc.wantOK, days)
			}
			if ok && math.Abs(days-tc.wantDays) > tc.tol {
				t.Fatalf("days = %v, want %v ± %v", days, tc.wantDays, tc.tol)
			}
		})
	}
}
