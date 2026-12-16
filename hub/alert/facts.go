package alert

import (
	"bytes"
	"encoding/json"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// Facts are the numbers and names an alert's text is made of, so that the
// panel can phrase it in the reader's language (D38). Zero fields are left out.
// Label, metric and probe target come from agents or users: the panel shows
// them as plain text only.
type Facts struct {
	Metric      string   `json:"metric,omitempty"`       // metric, anomaly
	Label       string   `json:"label,omitempty"`        // metric, anomaly
	Op          string   `json:"op,omitempty"`           // metric: > or <; anomaly: the side watched unless direction_both
	Threshold   *float64 `json:"threshold,omitempty"`    // metric; offline: seconds
	DurationSec int      `json:"duration_sec,omitempty"` // metric, anomaly
	GapSec      int64    `json:"gap_sec,omitempty"`      // offline: seconds without a report
	ProbeKind   string   `json:"probe_kind,omitempty"`   // probe
	ProbeTarget string   `json:"probe_target,omitempty"` // probe
	Failures    int      `json:"failures,omitempty"`     // probe: failures in a row

	// Anomaly rules (phase 5): the baseline the value was judged against,
	// rounded to two decimals as the detail text rounds them.
	DirectionBoth bool     `json:"direction_both,omitempty"` // anomaly: both sides watched
	Sensitivity   *float64 `json:"sensitivity,omitempty"`    // anomaly: the rule's threshold, in standard deviations
	Mean          *float64 `json:"mean,omitempty"`           // anomaly: the baseline mean
	Lo            *float64 `json:"lo,omitempty"`             // anomaly: the low end of the expected range
	Hi            *float64 `json:"hi,omitempty"`             // anomaly: the high end of the expected range
}

// metricFacts describes a metric rule's alert on one label; the value itself
// is the alert's value.
func metricFacts(r *store.AlertRule, label string) Facts {
	th := r.Threshold
	return Facts{Metric: r.Metric, Label: label, Op: r.Op, Threshold: &th, DurationSec: r.DurationSec}
}

// offlineFacts describes an offline alert: the gap since the last report and
// the effective threshold, both in seconds.
func offlineFacts(gapMS int64, thresholdSec float64) Facts {
	return Facts{Threshold: &thresholdSec, GapSec: gapMS / 1000}
}

// probeFacts describes a failing probe; its last value is the alert's value.
func probeFacts(p *store.Probe, need int) Facts {
	return Facts{ProbeKind: p.Kind, ProbeTarget: p.Target, Failures: need}
}

// encodeFacts is the facts column's value, without HTML escaping so that
// the stored text reads as written (op ">" stays ">"). Encoding cannot fail
// for this type, except for a non-finite threshold, which no rule can hold;
// facts are then left empty (read as null) rather than failing the alert.
func encodeFacts(f Facts) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(f); err != nil {
		return ""
	}
	return string(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}
