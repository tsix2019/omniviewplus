package report

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

// dash stands for a missing value.
const dash = "—"

// fmtFixed formats v with the given number of decimals and never shows "-0".
func fmtFixed(v float64, decimals int) string {
	v = round(v, decimals)
	if v == 0 {
		v = 0 // turns -0 into 0
	}
	return strconv.FormatFloat(v, 'f', decimals, 64)
}

// fmtPct formats a percentage: fmtPct(96.4321, 2) == "96.43%".
func fmtPct(v float64, decimals int) string { return fmtFixed(v, decimals) + "%" }

// fmtOptPct formats an optional percentage with one decimal, or a dash.
func fmtOptPct(v *float64) string {
	if v == nil {
		return dash
	}
	return fmtPct(*v, 1)
}

// fmtChange formats a change in percentage points with an explicit sign:
// +5.0, -0.8, 0.0, or a dash.
func fmtChange(v *float64) string {
	if v == nil {
		return dash
	}
	s := fmtFixed(*v, 1)
	if round(*v, 1) > 0 {
		s = "+" + s
	}
	return s
}

// byteUnits are the binary units of fmtBytes.
var byteUnits = []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}

// fmtBytes formats a byte count with binary units: 512 B, 1.5 KiB, 400.0 GiB.
// A value that would show as 1024.0 of a unit moves to the next one.
func fmtBytes(n int64) string {
	v := math.Abs(float64(n))
	i := 0
	for i < len(byteUnits)-1 && round(v, 1) >= 1024 {
		v /= 1024
		i++
	}
	sign := ""
	if n < 0 {
		sign = "-"
	}
	if i == 0 {
		return fmt.Sprintf("%s%d B", sign, int64(v))
	}
	return sign + strconv.FormatFloat(v, 'f', 1, 64) + " " + byteUnits[i]
}

// fmtDays formats a number of days with one decimal in the report language.
func fmtDays(v float64, t *texts) string { return fmt.Sprintf(t.DaysFmt, fmtFixed(v, 1)) }

// fmtDate formats the calendar date of ms in loc as 2006-01-02.
func fmtDate(ms int64, loc *time.Location) string {
	return time.UnixMilli(ms).In(loc).Format("2006-01-02")
}

// fmtDateTime formats ms in loc as 2006-01-02 15:04 MST.
func fmtDateTime(ms int64, loc *time.Location) string {
	return time.UnixMilli(ms).In(loc).Format("2006-01-02 15:04 MST")
}

// fmtRange formats a period as its first and last calendar day: the end is
// exclusive, so the last day is the one containing end-1ms.
func fmtRange(start, end int64, loc *time.Location) string {
	return fmtDate(start, loc) + " – " + fmtDate(end-1, loc)
}
