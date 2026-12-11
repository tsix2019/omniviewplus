package statuspage

import (
	"strconv"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// show renders an optional percentage for comparison.
func show(p *float64) string {
	if p == nil {
		return "null"
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

func TestDeviceUptime(t *testing.T) {
	cases := []struct {
		name      string
		down      []store.DownInterval
		createdAt int64
		from, to  int64
		want      string
	}{
		{"no downtime", nil, 0, 0, 1000, "100"},
		{"half of the window", []store.DownInterval{{From: 250, To: 750}}, 0, 0, 1000, "50"},
		{"still offline counts up to the window end", []store.DownInterval{{From: 600, To: 0}}, 0, 0, 1000, "60"},
		{"interval starting before the window is clipped", []store.DownInterval{{From: 500, To: 1200}}, 0, 1000, 2000, "80"},
		{"interval ending after the window is clipped", []store.DownInterval{{From: 1800, To: 5000}}, 0, 1000, 2000, "80"},
		{"overlapping intervals are not counted twice", []store.DownInterval{{From: 100, To: 600}, {From: 400, To: 800}}, 0, 0, 1000, "30"},
		{"offline for the whole window", []store.DownInterval{{From: 0, To: 5000}}, 0, 1000, 2000, "0"},
		{"window starts at device creation", []store.DownInterval{{From: 750, To: 1000}}, 500, 0, 1000, "50"},
		{"device created after the window", nil, 2000, 0, 1000, "null"},
		{"empty window", nil, 0, 1000, 1000, "null"},
		{"rounded to two decimals", []store.DownInterval{{From: 0, To: 1}}, 0, 0, 3, "66.67"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := show(deviceUptime(tc.down, tc.createdAt, tc.from, tc.to)); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProbeUptime(t *testing.T) {
	hours := []store.ProbeHour{{TS: 0, OK: 0, Total: 60}, {TS: 3_600_000, OK: 60, Total: 60}, {TS: 7_200_000, OK: 30, Total: 60}}
	cases := []struct {
		name     string
		hours    []store.ProbeHour
		from, to int64
		want     string
	}{
		{"all buckets", hours, 0, 10_800_000, "50"},
		{"only buckets inside the window", hours, 3_600_000, 10_800_000, "75"},
		{"end is exclusive", hours, 0, 7_200_000, "50"},
		{"no buckets in the window", hours, 10_800_000, 14_400_000, "null"},
		{"no data", nil, 0, 10_800_000, "null"},
		{"buckets without checks", []store.ProbeHour{{TS: 0, OK: 0, Total: 0}}, 0, 3_600_000, "null"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := show(probeUptime(tc.hours, tc.from, tc.to)); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestFloors(t *testing.T) {
	const ts = int64(1_803_902_400_000 + 3_723_000) // 2027-03-01T13:02:03Z
	if got := floorHour(ts); got != 1_803_902_400_000+3_600_000 {
		t.Errorf("floorHour = %d", got)
	}
	if got := floorDay(ts); got != 1_803_859_200_000 {
		t.Errorf("floorDay = %d", got)
	}
}
