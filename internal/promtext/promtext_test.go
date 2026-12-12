package promtext

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestMetricNameAndType(t *testing.T) {
	cases := []struct{ metric, name, typ string }{
		{"cpu.usage", "ovp_cpu_usage", "gauge"},
		{"cpu.core.usage", "ovp_cpu_core_usage", "gauge"},
		{"load.1", "ovp_load_1", "gauge"},
		{"net.rx_total", "ovp_net_rx_total", "counter"},
		{"net.tx_total", "ovp_net_tx_total", "counter"},
		{"mem.total", "ovp_mem_total", "untyped"},
		{"gpu.mem_total", "ovp_gpu_mem_total", "untyped"},
		{"disk.total", "ovp_disk_total", "untyped"},
		{"smart.power_on_hours", "ovp_smart_power_on_hours", "gauge"},
		{"weird-name:x", "ovp_weird_name_x", "gauge"},
	}
	for _, c := range cases {
		if got := MetricName(c.metric); got != c.name {
			t.Errorf("MetricName(%q) = %q, want %q", c.metric, got, c.name)
		}
		if got := TypeFor(c.metric); got != c.typ {
			t.Errorf("TypeFor(%q) = %q, want %q", c.metric, got, c.typ)
		}
	}
}

func TestEscaping(t *testing.T) {
	if got, want := EscapeLabelValue("a\"b\\c\nd"), `a\"b\\c\nd`; got != want {
		t.Errorf("EscapeLabelValue = %q, want %q", got, want)
	}
	if got, want := EscapeHelp("a\"b\\c\nd"), `a"b\\c\nd`; got != want { // quotes stay as they are in HELP
		t.Errorf("EscapeHelp = %q, want %q", got, want)
	}
	if got := EscapeLabelValue("ok\xffbad"); !strings.Contains(got, "\uFFFD") || strings.Contains(got, "\xff") {
		t.Errorf("invalid UTF-8 not replaced: %q", got)
	}
	if got := EscapeLabelValue("/mnt/数据"); got != "/mnt/数据" {
		t.Errorf("valid UTF-8 changed: %q", got)
	}
}

func TestFormatValue(t *testing.T) {
	cases := map[float64]string{
		0: "0", 1: "1", 42.5: "42.5", -3: "-3", 16e9: "1.6e+10", 0.000125: "0.000125",
		math.Inf(1): "+Inf", math.Inf(-1): "-Inf",
	}
	for v, want := range cases {
		if got := FormatValue(v); got != want {
			t.Errorf("FormatValue(%v) = %q, want %q", v, got, want)
		}
	}
	if got := FormatValue(math.NaN()); got != "NaN" {
		t.Errorf("FormatValue(NaN) = %q", got)
	}
}

func TestWriter_ExactOutput(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.Family("ovp_cpu_usage", "gauge", "OmniViewPlus metric cpu.usage")
	w.Sample("ovp_cpu_usage", []Label{{"device", "web \"01\"\\edge\nx"}, {"device_id", "1"}, {"label", ""}}, 42.5, 1700000000000)
	w.Sample("ovp_cpu_usage", []Label{{"device", "nas"}, {"device_id", "2"}, {"label", ""}}, 7, 0)
	w.Family("ovp_up", "gauge", "line one\nline two \\ end")
	w.Sample("ovp_up", nil, 1, 0)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	want := `# HELP ovp_cpu_usage OmniViewPlus metric cpu.usage
# TYPE ovp_cpu_usage gauge
ovp_cpu_usage{device="web \"01\"\\edge\nx",device_id="1",label=""} 42.5 1700000000000
ovp_cpu_usage{device="nas",device_id="2",label=""} 7
# HELP ovp_up line one\nline two \\ end
# TYPE ovp_up gauge
ovp_up 1
`
	if buf.String() != want {
		t.Fatalf("output:\n%s\nwant:\n%s", buf.String(), want)
	}

	// What was written parses back to the same data.
	fams, err := Parse(&buf)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(fams) != 2 || fams[0].Name != "ovp_cpu_usage" || fams[0].Type != "gauge" || len(fams[0].Samples) != 2 {
		t.Fatalf("families = %+v", fams)
	}
	s := fams[0].Samples[0]
	if s.Labels["device"] != "web \"01\"\\edge\nx" || s.Labels["label"] != "" || s.Value != 42.5 || s.TS != 1700000000000 {
		t.Fatalf("sample = %+v", s)
	}
	if fams[0].Samples[1].TS != 0 || fams[1].Help != "line one\nline two \\ end" {
		t.Fatalf("second sample or help wrong: %+v / %q", fams[0].Samples[1], fams[1].Help)
	}
}

func TestParse_Empty(t *testing.T) {
	fams, err := Parse(strings.NewReader(""))
	if err != nil || len(fams) != 0 {
		t.Fatalf("empty input: %v, %v", fams, err)
	}
}

func TestParse_SpecialValues(t *testing.T) {
	fams, err := Parse(strings.NewReader("a NaN\nb +Inf 5\nc{x=\"1\"} -Inf\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !math.IsNaN(fams[0].Samples[0].Value) || !math.IsInf(fams[1].Samples[0].Value, 1) ||
		fams[1].Samples[0].TS != 5 || !math.IsInf(fams[2].Samples[0].Value, -1) || fams[0].Type != "untyped" {
		t.Fatalf("families = %+v", fams)
	}
}

func TestParse_Rejects(t *testing.T) {
	cases := map[string]string{
		"no trailing line feed":   "a 1",
		"TYPE after sample":       "a 1\n# TYPE a gauge\n",
		"second TYPE":             "# TYPE a gauge\n# TYPE a gauge\na 1\n",
		"second HELP":             "# HELP a x\n# HELP a y\na 1\n",
		"unknown type":            "# TYPE a meter\na 1\n",
		"group split":             "a 1\nb 1\na{x=\"1\"} 2\n",
		"duplicate sample":        "a{x=\"1\"} 1\na{x=\"1\"} 2\n",
		"duplicate label":         "a{x=\"1\",x=\"2\"} 1\n",
		"bad metric name":         "9a 1\n",
		"bad label name":          "a{9x=\"1\"} 1\n",
		"unterminated label":      "a{x=\"1} 1\n",
		"raw newline in label":    "a{x=\"1\n2\"} 1\n",
		"bad escape":              "a{x=\"\\t\"} 1\n",
		"unquoted label value":    "a{x=1} 1\n",
		"missing value":           "a{x=\"1\"}\n",
		"bad value":               "a one\n",
		"bad timestamp":           "a 1 soon\n",
		"float timestamp":         "a 1 1.5\n",
		"extra field":             "a 1 2 3\n",
		"unterminated label list": "a{x=\"1\" 1\n",
	}
	for name, in := range cases {
		if _, err := Parse(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted %q", name, in)
		}
	}
}

// Label values come from interface names, mount points and container names,
// which other users or containers on the host can choose. None of them may
// break out of the label value or forge another line.
func TestWriter_HostileLabelValues(t *testing.T) {
	hostile := []string{
		"\"} 1\novp_forged 1\n",
		`\`,
		`\"`,
		"\\\n\"",
		"a\r\nb",
		"\x00nul",
		"# TYPE ovp_x counter",
		"} 99 1700000000000",
		"tab\there",
		"bad\xff\xfeutf8",
		"\u2028line separator",
		strings.Repeat(`\"`, 1000),
	}
	for _, v := range hostile {
		var buf bytes.Buffer
		w := NewWriter(&buf)
		w.Family("ovp_disk_usage", "gauge", v)
		w.Sample("ovp_disk_usage", []Label{{"label", v}}, 1, 0)
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(buf.String(), "\n"); n != 3 {
			t.Errorf("%q: output has %d lines, want 3:\n%s", v, n, buf.String())
		}
		fams, err := Parse(&buf)
		if err != nil {
			t.Errorf("%q: output does not parse: %v", v, err)
			continue
		}
		want := strings.ToValidUTF8(v, "\uFFFD")
		if len(fams) != 1 || len(fams[0].Samples) != 1 || fams[0].Samples[0].Labels["label"] != want || fams[0].Help != want {
			t.Errorf("%q: parsed back as %+v", v, fams)
		}
	}
}

func FuzzLabelValueRoundTrip(f *testing.F) {
	for _, s := range []string{"", "eth0", "/mnt/a \"b\"\\c\nd", "\xff", `\n`, "\"}\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		var buf bytes.Buffer
		w := NewWriter(&buf)
		w.Family("ovp_m", "gauge", v)
		w.Sample("ovp_m", []Label{{"label", v}}, 1, 0)
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		fams, err := Parse(&buf)
		if err != nil {
			t.Fatalf("%q: %v", v, err)
		}
		want := strings.ToValidUTF8(v, "\uFFFD")
		if len(fams) != 1 || len(fams[0].Samples) != 1 || fams[0].Samples[0].Labels["label"] != want || fams[0].Help != want {
			t.Fatalf("%q: parsed back as %+v", v, fams)
		}
	})
}

// Parse must reject malformed input with an error, never a panic.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"", "a 1\n", "# HELP a x\n# TYPE a gauge\na{x=\"1\"} 1 2\n", "a{", "a{x=\"\\", "# TYPE", "# HELP \n", "a{} 1\n", "{} 1\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		_, _ = Parse(strings.NewReader(in))
	})
}
