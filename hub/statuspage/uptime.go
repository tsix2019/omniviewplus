package statuspage

import (
	"math"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	hourMS      = int64(3_600_000)
	dayMS       = 24 * hourMS
	historyDays = 30
)

func floorHour(ms int64) int64 { return ms - ms%hourMS }

// floorDay returns the start of the UTC day containing ms.
func floorDay(ms int64) int64 { return ms - ms%dayMS }

// percent returns part/whole as a percentage floored to two decimals, or
// nil when whole is not positive. Floored, not rounded: 100 means no
// downtime at all, so 99.995 shows as 99.99. part*10000 is computed before
// the division because part and whole are integral counts: an exact
// result then stays exact, where part/whole*10000 may land just below it
// (3/10000*10000 = 2.9999…) and floor a whole step down.
func percent(part, whole float64) *float64 {
	if whole <= 0 {
		return nil
	}
	v := math.Floor(part*10000/whole) / 100
	return &v
}

// deviceUptime returns the share of [fromMS, toMS) the device was not
// offline. down must be ordered by From; an interval with To == 0 is
// still open. The window is shortened to start at createdAt; nil means
// the device did not exist during the window.
func deviceUptime(down []store.DownInterval, createdAt, fromMS, toMS int64) *float64 {
	if createdAt > fromMS {
		fromMS = createdAt
	}
	if toMS <= fromMS {
		return nil
	}
	var off int64
	cursor := fromMS // everything before cursor is already accounted for
	for _, iv := range down {
		start, end := iv.From, iv.To
		if end == 0 || end > toMS {
			end = toMS
		}
		if start < cursor {
			start = cursor
		}
		if end > start {
			off += end - start
			cursor = end
		}
	}
	return percent(float64(toMS-fromMS-off), float64(toMS-fromMS))
}

// probeUptime returns the success rate of the hourly buckets with
// fromMS <= TS < toMS, or nil when they hold no checks.
func probeUptime(hours []store.ProbeHour, fromMS, toMS int64) *float64 {
	var ok, total int64
	for _, h := range hours {
		if h.TS >= fromMS && h.TS < toMS {
			ok += h.OK
			total += h.Total
		}
	}
	return percent(float64(ok), float64(total))
}
