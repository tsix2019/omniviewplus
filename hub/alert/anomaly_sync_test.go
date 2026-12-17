package alert

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// anomalyRefused reports whether the API refuses an anomaly rule on metric
// (P5-m), asking normalizeAnomaly itself, so that these tests follow the hub
// whatever way a metric is refused.
func anomalyRefused(metric string) bool {
	r := store.AlertRule{Kind: "anomaly", Metric: metric, Op: ">"}
	return normalizeAnomaly(&r) != nil
}

// catalogMetrics is every metric the hub knows a unit or a direction of.
func catalogMetrics() []string {
	set := map[string]bool{}
	for m := range metricUnits {
		set[m] = true
	}
	for m := range anomalyMonotonic {
		set[m] = true
	}
	out := make([]string, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

var (
	docMetric = regexp.MustCompile("`([a-z0-9_.]+)`")
	docAmount = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*(MiB|KiB)?`)
)

// docAmountValue reads the leading amount of a table cell: "64 MiB",
// "128 KiB/s", "2 points", "0.5", "6 个百分点".
func docAmountValue(t *testing.T, cell string) float64 {
	t.Helper()
	m := docAmount.FindStringSubmatch(strings.TrimSpace(cell))
	if m == nil {
		t.Fatalf("no amount in table cell %q", cell)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		t.Fatal(err)
	}
	switch m[2] {
	case "MiB":
		v *= 1 << 20
	case "KiB":
		v *= 1 << 10
	}
	return v
}

type floorRow struct {
	floor, smallest float64
	metrics         []string
	line            string
}

// floorTable reads the noise floor table of the alerts guide: the rows after
// the header line that starts with header and its |---| line.
func floorTable(t *testing.T, rel, header string) []floorRow {
	t.Helper()
	lines := strings.Split(repoFile(t, rel), "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, header) {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("%s: no table starting with %q", rel, header)
	}
	var rows []floorRow
	for _, l := range lines[start+2:] {
		if !strings.HasPrefix(l, "|") {
			break
		}
		cells := strings.Split(strings.Trim(l, "|"), "|")
		if len(cells) != 4 {
			t.Fatalf("%s: a row of the noise floor table has %d cells, want 4: %s", rel, len(cells), l)
		}
		row := floorRow{floor: docAmountValue(t, cells[1]), smallest: docAmountValue(t, cells[2]), line: l}
		for _, m := range docMetric.FindAllStringSubmatch(cells[3], -1) {
			row.metrics = append(row.metrics, m[1])
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		t.Fatalf("%s: the noise floor table has no rows", rel)
	}
	return rows
}

// The noise floor tables of the alerts guide (en and zh) state the floors of
// anomaly_floor.go (P5-k, phase 6 item 9): each metric an anomaly rule may
// use is listed once, with its floor; the smallest unusual change is the
// floor at the default sensitivity; one row covers metrics outside the
// catalog; no refused metric is listed.
func TestAnomalyFloorDocsMatchTheCode(t *testing.T) {
	for _, doc := range []struct{ path, header string }{
		{"site/guide/alerts.md", "| Unit | Floor"},
		{"site/zh/guide/alerts.md", "| 单位 | 下限"},
	} {
		seen := map[string]int{}
		other := 0
		for _, r := range floorTable(t, doc.path, doc.header) {
			if r.smallest != anomalyDefaultThreshold*r.floor {
				t.Errorf("%s: smallest change %v is not %v x the floor %v: %s", doc.path, r.smallest, anomalyDefaultThreshold, r.floor, r.line)
			}
			if len(r.metrics) == 0 {
				other++
				if r.floor != anomalyNoiseFloors[unitOther] {
					t.Errorf("%s: the floor of metrics outside the catalog is %v, the hub uses %v", doc.path, r.floor, anomalyNoiseFloors[unitOther])
				}
				continue
			}
			for _, m := range r.metrics {
				seen[m]++
				if _, ok := metricUnits[m]; !ok {
					t.Errorf("%s: %s is not in the hub's catalog (metricUnits)", doc.path, m)
					continue
				}
				if anomalyRefused(m) {
					t.Errorf("%s: %s is listed, but the API refuses anomaly rules on it", doc.path, m)
				}
				if got := anomalyNoiseFloor(m); got != r.floor {
					t.Errorf("%s: %s has the floor %v in the guide, %v in anomaly_floor.go", doc.path, m, r.floor, got)
				}
			}
		}
		if other != 1 {
			t.Errorf("%s: %d rows for metrics outside the catalog, want 1", doc.path, other)
		}
		for _, m := range catalogMetrics() {
			if !anomalyRefused(m) && seen[m] != 1 {
				t.Errorf("%s: %s is listed %d times in the noise floor table, want once", doc.path, m, seen[m])
			}
		}
	}
}

// The web panel's ANOMALY_REFUSED (web/src/models/anomalyRule.ts) is exactly
// the set of catalog metrics the API refuses (P5-m, phase 6 item 9), and its
// per-client prefix is the hub's (preflight B8).
func TestWebAnomalyRefusalsMatchTheHub(t *testing.T) {
	const file = "web/src/models/anomalyRule.ts"
	src := repoFile(t, file)
	m := regexp.MustCompile(`(?s)const ANOMALY_REFUSED = new Set\(\[(.*?)\]\)`).FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("%s: no ANOMALY_REFUSED set", file)
	}
	web := map[string]bool{}
	for _, q := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(m[1], -1) {
		web[q[1]] = true
	}
	for _, metric := range catalogMetrics() {
		if anomalyRefused(metric) && !web[metric] {
			t.Errorf("%s: ANOMALY_REFUSED lacks %s, which the API refuses", file, metric)
		}
	}
	for metric := range web {
		if !anomalyRefused(metric) {
			t.Errorf("%s: ANOMALY_REFUSED has %s, which the API accepts", file, metric)
		}
	}
	if want := "metric.startsWith('" + metrics.ClientPrefix + "')"; !strings.Contains(src, want) {
		t.Errorf("%s: anomalyMetricAllowed does not refuse the per-client prefix with %s", file, want)
	}
}
