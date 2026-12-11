package dashboard

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// specExample is the layout from the phase 2 spec, section 8.2, plus a
// text widget.
const specExample = `{"cols": 12, "widgets": [
  {"id": "w1", "x": 0, "y": 0, "w": 6, "h": 4, "type": "chart",
   "title": "CPU", "options": {"devices": [1, 2], "metric": "cpu.usage", "label": "", "range": "24h", "stat": "avg"}},
  {"id": "w2", "x": 6, "y": 0, "w": 3, "h": 2, "type": "stat",
   "title": "", "options": {"device": 1, "metric": "mem.usage", "label": ""}},
  {"id": "w3", "x": 6, "y": 2, "w": 6, "h": 4, "type": "status_list",
   "title": "", "options": {"group": "", "show": "devices"}},
  {"id": "w4", "x": 0, "y": 4, "w": 6, "h": 4, "type": "alert_list",
   "title": "", "options": {"state": "firing", "limit": 10}},
  {"id": "w5", "x": 0, "y": 8, "w": 12, "h": 1, "type": "text",
   "title": "Notes", "options": {"text": "On call: see the wiki."}}
]}`

func TestNormalizeAcceptsSpecExample(t *testing.T) {
	out, err := Normalize([]byte(specExample))
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	var l Layout
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatalf("canonical form is not JSON: %v", err)
	}
	if l.Cols != 12 || len(l.Widgets) != 5 || l.Widgets[0].Type != TypeChart || l.Widgets[4].Type != TypeText {
		t.Fatalf("unexpected layout: %+v", l)
	}
	var chart ChartOptions
	if err := json.Unmarshal(l.Widgets[0].Options, &chart); err != nil || len(chart.Devices) != 2 || chart.Range != "24h" {
		t.Fatalf("chart options: %+v, %v", chart, err)
	}
	again, err := Normalize([]byte(out))
	if err != nil || again != out {
		t.Fatalf("canonical form is not stable:\n%s\n%s\n%v", out, again, err)
	}
}

func TestNormalizeEmptyLayout(t *testing.T) {
	out, err := Normalize([]byte(`{"cols": 12, "widgets": []}`))
	if err != nil || out != `{"cols":12,"widgets":[]}` {
		t.Fatalf("out = %s, err = %v", out, err)
	}
	// A missing widgets key is stored as an empty array, never null.
	out, err = Normalize([]byte(`{"cols": 12}`))
	if err != nil || out != `{"cols":12,"widgets":[]}` {
		t.Fatalf("out = %s, err = %v", out, err)
	}
}

// widget returns a one-widget layout with the given widget JSON.
func widget(w string) string { return `{"cols": 12, "widgets": [` + w + `]}` }

func manyWidgets(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf(`{"id":"w%d","x":0,"y":%d,"w":1,"h":1,"type":"text","title":"","options":{"text":""}}`, i, i)
	}
	return `{"cols": 12, "widgets": [` + strings.Join(parts, ",") + `]}`
}

func TestNormalizeLimits(t *testing.T) {
	if _, err := Normalize([]byte(manyWidgets(40))); err != nil {
		t.Fatalf("40 widgets rejected: %v", err)
	}
	if _, err := Normalize([]byte(manyWidgets(41))); err == nil || !strings.Contains(err.Error(), "at most 40") {
		t.Fatalf("41 widgets: err = %v", err)
	}
	fits := widget(`{"id":"a","x":6,"y":0,"w":6,"h":1,"type":"text","title":"","options":{"text":""}}`)
	if _, err := Normalize([]byte(fits)); err != nil {
		t.Fatalf("x + w == cols rejected: %v", err)
	}
}

func TestNormalizeRejects(t *testing.T) {
	const text = `"type":"text","title":"","options":{"text":""}`
	cases := []struct {
		name    string
		layout  string
		wantErr string
	}{
		{"not json", `{`, "layout"},
		{"unknown top-level field", `{"cols": 12, "widgets": [], "rows": 3}`, "layout"},
		{"trailing data", `{"cols": 12, "widgets": []} {}`, "layout"},
		{"cols zero", `{"cols": 0, "widgets": []}`, "cols"},
		{"cols too large", `{"cols": 25, "widgets": []}`, "cols"},
		{"x + w exceeds cols", widget(`{"id":"a","x":7,"y":0,"w":6,"h":1,` + text + `}`), "widgets[0]: x + w"},
		{"x + w overflows", widget(`{"id":"a","x":5000000000000000000,"y":0,"w":5000000000000000000,"h":1,` + text + `}`), "widgets[0]: x + w"},
		{"huge x", widget(`{"id":"a","x":9223372036854775807,"y":0,"w":1,"h":1,` + text + `}`), "widgets[0]: x + w"},
		{"negative x", widget(`{"id":"a","x":-1,"y":0,"w":6,"h":1,` + text + `}`), "widgets[0]"},
		{"zero width", widget(`{"id":"a","x":0,"y":0,"w":0,"h":1,` + text + `}`), "widgets[0]"},
		{"zero height", widget(`{"id":"a","x":0,"y":0,"w":1,"h":0,` + text + `}`), "widgets[0]"},
		{"height too large", widget(`{"id":"a","x":0,"y":0,"w":1,"h":51,` + text + `}`), "widgets[0]"},
		{"row too large", widget(`{"id":"a","x":0,"y":1001,"w":1,"h":1,` + text + `}`), "widgets[0]"},
		{"empty id", widget(`{"id":"","x":0,"y":0,"w":1,"h":1,` + text + `}`), "widgets[0].id"},
		{"id with a space", widget(`{"id":"a b","x":0,"y":0,"w":1,"h":1,` + text + `}`), "widgets[0].id"},
		{"duplicate id", `{"cols": 12, "widgets": [{"id":"a","x":0,"y":0,"w":1,"h":1,` + text + `},{"id":"a","x":1,"y":0,"w":1,"h":1,` + text + `}]}`, "widgets[1].id"},
		{"title too long", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"` + strings.Repeat("t", 101) + `","options":{"text":""}}`), "widgets[0].title"},
		{"unknown widget field", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"z":1,` + text + `}`), "layout"},
		{"unknown type", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"iframe","title":"","options":{}}`), "widgets[0].type"},
		{"missing options", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":""}`), "widgets[0].options"},
		{"null options", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"","options":null}`), "widgets[0].options"},
		{"unknown option field", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"","options":{"text":"","html":"<b>"}}`), "widgets[0].options"},
		{"text too long", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"","options":{"text":"` + strings.Repeat("t", 4001) + `"}}`), "text"},
		{"chart without devices", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "devices"},
		{"chart with 21 devices", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "devices"},
		{"chart with device id 0", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[0],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "devices"},
		{"chart with a bad metric", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"CPU Usage","label":"","range":"24h","stat":"avg"}}`), "metric"},
		{"chart with a bad range", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"","range":"2h","stat":"avg"}}`), "range"},
		{"chart with a bad stat", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"","range":"24h","stat":"p99"}}`), "stat"},
		{"chart with a long label", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"` + strings.Repeat("l", 129) + `","range":"24h","stat":"avg"}}`), "label"},
		{"stat without a device", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"stat","title":"","options":{"metric":"mem.usage","label":""}}`), "device"},
		{"stat with chart options", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"stat","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "widgets[0].options"},
		{"status list with a bad show", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"status_list","title":"","options":{"group":"","show":"alerts"}}`), "show"},
		{"status list with a long group", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"status_list","title":"","options":{"group":"` + strings.Repeat("g", 65) + `","show":"devices"}}`), "group"},
		{"alert list with a bad state", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"alert_list","title":"","options":{"state":"open","limit":10}}`), "state"},
		{"alert list with limit 0", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"alert_list","title":"","options":{"state":"firing","limit":0}}`), "limit"},
		{"alert list with limit 51", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"alert_list","title":"","options":{"state":"firing","limit":51}}`), "limit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Normalize([]byte(tc.layout))
			if err == nil {
				t.Fatalf("accepted an invalid layout")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %q, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

// TestNormalizeCleansDisplayText covers decision D2: shared dashboards are
// shown to every user, so the text a widget displays loses bidi and control
// characters. Only the text widget keeps its line breaks.
func TestNormalizeCleansDisplayText(t *testing.T) {
	in := `{"cols": 12, "widgets": [
  {"id": "c", "x": 0, "y": 0, "w": 6, "h": 4, "type": "chart", "title": "  CPU\u202egnp.exe\u0007  ",
   "options": {"devices": [1], "metric": "cpu.usage", "label": " a\u2066b\n ", "range": "24h", "stat": "avg"}},
  {"id": "s", "x": 6, "y": 0, "w": 3, "h": 2, "type": "stat", "title": "",
   "options": {"device": 1, "metric": "mem.usage", "label": "\u202dx\ty"}},
  {"id": "l", "x": 6, "y": 2, "w": 6, "h": 4, "type": "status_list", "title": "",
   "options": {"group": " web\u202e ", "show": "devices"}},
  {"id": "t", "x": 0, "y": 4, "w": 12, "h": 2, "type": "text", "title": "Notes",
   "options": {"text": "  line1\r\nline2\u0007\u202e\rline3\tend\n\n"}}
]}`
	out, err := Normalize([]byte(in))
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	var l Layout
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatalf("canonical form is not JSON: %v", err)
	}
	if l.Widgets[0].Title != "CPUgnp.exe" {
		t.Errorf("title = %q", l.Widgets[0].Title)
	}
	var chart ChartOptions
	var stat StatOptions
	var list StatusListOptions
	var text TextOptions
	for i, v := range []any{&chart, &stat, &list, &text} {
		if err := json.Unmarshal(l.Widgets[i].Options, v); err != nil {
			t.Fatalf("widget %d options: %v", i, err)
		}
	}
	if chart.Label != "ab" || stat.Label != "xy" || list.Group != "web" {
		t.Errorf("label %q, label %q, group %q", chart.Label, stat.Label, list.Group)
	}
	if text.Text != "line1\nline2\nline3end" {
		t.Errorf("text = %q, want the line breaks kept and nothing else", text.Text)
	}
	if again, err := Normalize([]byte(out)); err != nil || again != out {
		t.Fatalf("cleaned form is not stable:\n%s\n%s\n%v", out, again, err)
	}

	// Lengths are checked after cleaning: control characters do not count,
	// and a cleaned value that is still too long is rejected.
	padded := widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"` + strings.Repeat(`t\u0007`, 100) + `","options":{"text":""}}`)
	if _, err := Normalize([]byte(padded)); err != nil {
		t.Errorf("100 characters plus controls rejected: %v", err)
	}
	long := widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"","options":{"text":"` + strings.Repeat(`\u202et`, 4001) + `"}}`)
	if _, err := Normalize([]byte(long)); err == nil || !strings.Contains(err.Error(), "text") {
		t.Errorf("4001 characters after cleaning: err = %v", err)
	}
}
