// Package attention computes the "needs attention" list.
package attention

import (
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// MinForecastPoints is the fewest hourly points a disk forecast needs.
const MinForecastPoints = 48

const msPerDay = 86_400_000.0

// Limits of the list, exported so that the periodic reports (hub/report)
// flag the same disks, certificates and domains as the panel.
const (
	// ForecastWindow is the span of disk.usage history a forecast is fitted to.
	ForecastWindow = 7 * 24 * time.Hour
	// ForecastHorizon is the most days ahead a disk is flagged as filling up.
	ForecastHorizon = 14.0
	// ExpiryDays: certificates and domains with fewer days left are listed.
	ExpiryDays = 30.0
)

// DiskForecast returns how many days from atMS a disk.usage series (the
// points of the ForecastWindow up to atMS) is projected to reach 100%. ok
// is false when the list does not flag it: the newest point is more than a
// day older than atMS (a device that stopped reporting days ago still has
// enough hourly points; its old trend is not extrapolated), DaysUntilFull
// gives no forecast, or the disk fills up later than ForecastHorizon.
func DiskForecast(points []store.Point, atMS int64) (days float64, ok bool) {
	if atMS-newestTS(points) > staleAfter.Milliseconds() {
		return 0, false
	}
	days, ok = DaysUntilFull(points, atMS)
	if !ok || days > ForecastHorizon {
		return 0, false
	}
	return days, true
}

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
