// Package dashboard validates custom dashboard layouts and serves the
// dashboard routes.
package dashboard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Layout limits. They match DashboardLayout and its widget schemas in
// proto/openapi.yaml.
const (
	MaxWidgets = 40
	maxCols    = 24
	maxRow     = 1000
	maxHeight  = 50
	maxTitle   = 100
	maxDevices = 20
	maxLabel   = 128
	maxGroup   = 64
	maxText    = 4000
	maxLimit   = 50
)

const (
	TypeChart      = "chart"
	TypeStat       = "stat"
	TypeStatusList = "status_list"
	TypeAlertList  = "alert_list"
	TypeText       = "text"
)

var (
	widgetIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	chartRanges = []string{"1h", "6h", "24h", "7d", "30d", "1y"}
	chartStats  = []string{"avg", "max"}
	listShows   = []string{"devices", "probes"}
	alertStates = []string{"firing", "resolved", "all"}
)

type Layout struct {
	Cols    int      `json:"cols"`
	Widgets []Widget `json:"widgets"`
}

type Widget struct {
	ID      string          `json:"id"`
	X       int             `json:"x"`
	Y       int             `json:"y"`
	W       int             `json:"w"`
	H       int             `json:"h"`
	Type    string          `json:"type"`
	Title   string          `json:"title"`
	Options json.RawMessage `json:"options"`
}

type ChartOptions struct {
	Devices []int64 `json:"devices"`
	Metric  string  `json:"metric"`
	Label   string  `json:"label"`
	Range   string  `json:"range"`
	Stat    string  `json:"stat"`
}

type StatOptions struct {
	Device int64  `json:"device"`
	Metric string `json:"metric"`
	Label  string `json:"label"`
}

type StatusListOptions struct {
	Group string `json:"group"`
	Show  string `json:"show"`
}

type AlertListOptions struct {
	State string `json:"state"`
	Limit int    `json:"limit"`
}

type TextOptions struct {
	Text string `json:"text"`
}

// Normalize validates raw layout JSON and returns its canonical encoding.
// The error message names the offending field, e.g.
// "widgets[2].options: range: ...".
//
// Text that the panel displays (titles, labels, group names, the text
// widget) is cleaned before its length is checked: bidi and control
// characters are removed (decision D2), because shared dashboards are shown
// to every user. The text widget keeps its line breaks. Referenced devices
// are not checked: they may be deleted later, and the panel shows them as
// missing (decision D19: dashboards keep stale ids).
func Normalize(raw []byte) (string, error) {
	var l Layout
	if err := strictDecode(raw, &l); err != nil {
		return "", fmt.Errorf("layout: %w", err)
	}
	if l.Cols < 1 || l.Cols > maxCols {
		return "", fmt.Errorf("cols: must be between 1 and %d", maxCols)
	}
	if len(l.Widgets) > MaxWidgets {
		return "", fmt.Errorf("widgets: at most %d widgets", MaxWidgets)
	}
	if l.Widgets == nil {
		l.Widgets = []Widget{}
	}
	seen := make(map[string]bool, len(l.Widgets))
	for i := range l.Widgets {
		w := &l.Widgets[i]
		at := fmt.Sprintf("widgets[%d]", i)
		if !widgetIDRe.MatchString(w.ID) {
			return "", fmt.Errorf("%s.id: must match %s", at, widgetIDRe)
		}
		if seen[w.ID] {
			return "", fmt.Errorf("%s.id: duplicate id %q", at, w.ID)
		}
		seen[w.ID] = true
		if w.X < 0 || w.Y < 0 || w.Y > maxRow || w.W < 1 || w.H < 1 || w.H > maxHeight {
			return "", fmt.Errorf("%s: need x >= 0, 0 <= y <= %d, w >= 1, 1 <= h <= %d", at, maxRow, maxHeight)
		}
		// w.X+w.W could overflow; with w.W >= 1 and l.Cols <= 24 this cannot.
		if w.W > l.Cols || w.X > l.Cols-w.W {
			return "", fmt.Errorf("%s: x + w must not exceed cols (%d)", at, l.Cols)
		}
		w.Title = cleanLine(w.Title, maxTitle)
		if utf8.RuneCountInString(w.Title) > maxTitle {
			return "", fmt.Errorf("%s.title: at most %d characters", at, maxTitle)
		}
		opts, err := normalizeOptions(w.Type, w.Options)
		if err != nil {
			return "", fmt.Errorf("%s.%w", at, err)
		}
		w.Options = opts
	}
	out, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// normalizeOptions checks options against the shape for typ and returns
// them re-encoded. Errors start with "type: " or "options: ". Each check
// method validates its options and cleans their display text in place.
func normalizeOptions(typ string, raw json.RawMessage) (json.RawMessage, error) {
	var opts interface{ check() error }
	switch typ {
	case TypeChart:
		opts = &ChartOptions{}
	case TypeStat:
		opts = &StatOptions{}
	case TypeStatusList:
		opts = &StatusListOptions{}
	case TypeAlertList:
		opts = &AlertListOptions{}
	case TypeText:
		opts = &TextOptions{}
	default:
		return nil, fmt.Errorf("type: unknown widget type %q", typ)
	}
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil, errors.New("options: required")
	}
	if err := strictDecode(raw, opts); err != nil {
		return nil, fmt.Errorf("options: %w", err)
	}
	if err := opts.check(); err != nil {
		return nil, fmt.Errorf("options: %w", err)
	}
	return json.Marshal(opts)
}

func (o *ChartOptions) check() error {
	if len(o.Devices) < 1 || len(o.Devices) > maxDevices {
		return fmt.Errorf("devices: need 1 to %d device ids", maxDevices)
	}
	for _, id := range o.Devices {
		if id < 1 {
			return errors.New("devices: ids must be positive")
		}
	}
	if err := checkSeries(o.Metric, &o.Label); err != nil {
		return err
	}
	if !slices.Contains(chartRanges, o.Range) {
		return fmt.Errorf("range: must be one of %v", chartRanges)
	}
	if !slices.Contains(chartStats, o.Stat) {
		return fmt.Errorf("stat: must be one of %v", chartStats)
	}
	return nil
}

func (o *StatOptions) check() error {
	if o.Device < 1 {
		return errors.New("device: must be a positive device id")
	}
	return checkSeries(o.Metric, &o.Label)
}

func (o *StatusListOptions) check() error {
	o.Group = cleanLine(o.Group, maxGroup)
	if utf8.RuneCountInString(o.Group) > maxGroup {
		return fmt.Errorf("group: at most %d characters", maxGroup)
	}
	if !slices.Contains(listShows, o.Show) {
		return fmt.Errorf("show: must be one of %v", listShows)
	}
	return nil
}

func (o *AlertListOptions) check() error {
	if !slices.Contains(alertStates, o.State) {
		return fmt.Errorf("state: must be one of %v", alertStates)
	}
	if o.Limit < 1 || o.Limit > maxLimit {
		return fmt.Errorf("limit: must be between 1 and %d", maxLimit)
	}
	return nil
}

func (o *TextOptions) check() error {
	o.Text = strings.TrimSpace(display.CleanMultiline(o.Text, 4*maxText))
	if utf8.RuneCountInString(o.Text) > maxText {
		return fmt.Errorf("text: at most %d characters", maxText)
	}
	return nil
}

// checkSeries checks a metric name and cleans the label in place.
func checkSeries(metric string, label *string) error {
	if !validate.MetricName(metric) {
		return errors.New("metric: not a valid metric name")
	}
	if metrics.IsClient(metric) {
		// Viewers create dashboards and shared ones are shown to everyone.
		return errors.New("metric: client traffic metrics cannot be shown on dashboards")
	}
	*label = cleanLine(*label, maxLabel)
	if utf8.RuneCountInString(*label) > maxLabel {
		return fmt.Errorf("label: at most %d characters", maxLabel)
	}
	return nil
}

// cleanLine removes control and bidi characters and surrounding spaces from
// single-line display text, as hub/api does for names (cleanText). It keeps
// up to 4*max characters, so that the caller's length check still rejects
// overlong input instead of silently truncating it.
func cleanLine(s string, max int) string {
	return strings.TrimSpace(display.Clean(s, 4*max))
}

// strictDecode decodes exactly one JSON value and rejects unknown fields
// and trailing data.
func strictDecode(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("unexpected data after the JSON value")
	}
	return nil
}
