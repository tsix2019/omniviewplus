// Package attention computes the "needs attention" list.
package attention

import "github.com/tsix2019/omniviewplus/hub/store"

// MinForecastPoints is the fewest hourly points a disk forecast needs.
const MinForecastPoints = 48

const msPerDay = 86_400_000.0

// DaysUntilFull returns how many days from nowMS the least-squares line
// through points reaches 100. ok is false when there are fewer than
// MinForecastPoints points, when all points share one timestamp, or when
// usage is not growing.
func DaysUntilFull(points []store.Point, nowMS int64) (days float64, ok bool) {
	n := float64(len(points))
	if len(points) < MinForecastPoints {
		return 0, false
	}
	// x is days relative to now, so the intercept is the fitted usage now.
	var sx, sy, sxx, sxy float64
	for _, p := range points {
		x := float64(p.TS-nowMS) / msPerDay
		sx += x
		sy += p.Avg
		sxx += x * x
		sxy += x * p.Avg
	}
	den := n*sxx - sx*sx
	if den < 1e-9 {
		return 0, false
	}
	slope := (n*sxy - sx*sy) / den
	atNow := (sy - slope*sx) / n
	if atNow >= 100 {
		return 0, true
	}
	if slope <= 0 {
		return 0, false
	}
	return (100 - atNow) / slope, true
}
