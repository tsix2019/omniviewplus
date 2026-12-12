// Package promtext writes and (for tests) strictly parses the Prometheus text
// exposition format, version 0.0.4.
package promtext

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ContentType is the Content-Type of a text exposition response.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// MetricName converts an internal metric name such as "cpu.usage" to its
// exported name "ovp_cpu_usage".
func MetricName(metric string) string {
	var b strings.Builder
	b.Grow(len(metric) + 4)
	b.WriteString("ovp_")
	for i := 0; i < len(metric); i++ {
		c := metric[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// TypeFor returns the exposition type of an internal metric.
// The two cumulative network counters are counters. Other names ending in
// "_total" are capacities, exported as untyped because a gauge must not carry
// the "_total" suffix. Everything else is a gauge.
func TypeFor(metric string) string {
	switch {
	case metric == "net.rx_total" || metric == "net.tx_total":
		return "counter"
	case strings.HasSuffix(MetricName(metric), "_total"):
		return "untyped"
	default:
		return "gauge"
	}
}

var (
	labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	helpEscaper  = strings.NewReplacer(`\`, `\\`, "\n", `\n`)
	helpUnescape = strings.NewReplacer(`\\`, `\`, `\n`, "\n")
)

// EscapeLabelValue escapes backslash, double quote and line feed, and replaces
// invalid UTF-8 with U+FFFD.
func EscapeLabelValue(s string) string {
	return labelEscaper.Replace(strings.ToValidUTF8(s, "\uFFFD"))
}

// EscapeHelp escapes backslash and line feed.
func EscapeHelp(s string) string {
	return helpEscaper.Replace(strings.ToValidUTF8(s, "\uFFFD"))
}

// FormatValue renders a sample value.
func FormatValue(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Label is one label pair of a sample.
type Label struct{ Name, Value string }

// Writer writes exposition lines. Callers must emit all samples of a family
// right after its Family call.
//
// Only label values and HELP text are escaped. Family and Sample trust the
// metric name, the type and the label names and write them as given, so
// callers must pass MetricName(...) for names, TypeFor(...) (or another
// valid type) for types, and constant label names. Never derive any of them
// from collected or user-supplied data; put such data in label values.
type Writer struct{ w *bufio.Writer }

// NewWriter returns a buffered Writer; call Flush when done.
func NewWriter(w io.Writer) *Writer { return &Writer{w: bufio.NewWriter(w)} }

// Family writes the HELP and TYPE lines of a metric family. name and typ
// are written unchecked; see Writer.
func (w *Writer) Family(name, typ, help string) {
	fmt.Fprintf(w.w, "# HELP %s %s\n# TYPE %s %s\n", name, EscapeHelp(help), name, typ)
}

// Sample writes one sample line. tsMS <= 0 omits the timestamp. name and
// the label names are written unchecked; label values are escaped. See Writer.
func (w *Writer) Sample(name string, labels []Label, value float64, tsMS int64) {
	w.w.WriteString(name)
	if len(labels) > 0 {
		w.w.WriteByte('{')
		for i, l := range labels {
			if i > 0 {
				w.w.WriteByte(',')
			}
			w.w.WriteString(l.Name)
			w.w.WriteString(`="`)
			w.w.WriteString(EscapeLabelValue(l.Value))
			w.w.WriteByte('"')
		}
		w.w.WriteByte('}')
	}
	w.w.WriteByte(' ')
	w.w.WriteString(FormatValue(value))
	if tsMS > 0 {
		w.w.WriteByte(' ')
		w.w.WriteString(strconv.FormatInt(tsMS, 10))
	}
	w.w.WriteByte('\n')
}

// Flush writes buffered data and returns the first write error.
func (w *Writer) Flush() error { return w.w.Flush() }

// ---------- strict parser (used by tests to validate output shape) ----------

// Sample is one parsed sample line.
type Sample struct {
	Name   string
	Labels map[string]string
	Value  float64
	TS     int64
}

// Family is one parsed metric family.
type Family struct {
	Name, Type, Help string
	Samples          []Sample
}

var (
	metricNameRE = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	labelNameRE  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	validTypes   = map[string]bool{"counter": true, "gauge": true, "histogram": true, "summary": true, "untyped": true}
)

// Parse reads a text exposition and enforces the format rules: trailing line
// feed, at most one HELP and TYPE per family, TYPE before samples, each family
// in one group, unique label sets, valid names and escapes.
func Parse(r io.Reader) ([]Family, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	if data[len(data)-1] != '\n' {
		return nil, errors.New("promtext: last line does not end with a line feed")
	}
	var (
		fams       []Family
		index      = map[string]int{}
		helpSeen   = map[string]bool{}
		typeSeen   = map[string]bool{}
		sampleSeen = map[string]bool{}
		cur        string
	)
	open := func(name string) (int, error) {
		if name == cur && len(fams) > 0 {
			return index[name], nil
		}
		if _, ok := index[name]; ok {
			return 0, fmt.Errorf("lines for %s are not in one group", name)
		}
		index[name] = len(fams)
		fams = append(fams, Family{Name: name, Type: "untyped"})
		cur = name
		return index[name], nil
	}
	for n, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		fail := func(format string, a ...any) error {
			return fmt.Errorf("promtext: line %d: %s", n+1, fmt.Sprintf(format, a...))
		}
		switch {
		case strings.TrimSpace(line) == "":
			continue
		case strings.HasPrefix(line, "# HELP "), strings.HasPrefix(line, "# TYPE "):
			name, text, _ := strings.Cut(line[len("# HELP "):], " ")
			if !metricNameRE.MatchString(name) {
				return nil, fail("invalid metric name %q", name)
			}
			i, err := open(name)
			if err != nil {
				return nil, fail("%v", err)
			}
			if strings.HasPrefix(line, "# HELP ") {
				if helpSeen[name] {
					return nil, fail("second HELP line for %s", name)
				}
				helpSeen[name] = true
				fams[i].Help = helpUnescape.Replace(text)
				continue
			}
			if typeSeen[name] {
				return nil, fail("second TYPE line for %s", name)
			}
			if len(fams[i].Samples) > 0 {
				return nil, fail("TYPE line for %s after its samples", name)
			}
			if !validTypes[text] {
				return nil, fail("unknown type %q", text)
			}
			typeSeen[name] = true
			fams[i].Type = text
		case strings.HasPrefix(line, "#"):
			continue
		default:
			s, err := parseSample(line)
			if err != nil {
				return nil, fail("%v", err)
			}
			i, err := open(s.Name)
			if err != nil {
				return nil, fail("%v", err)
			}
			key := sampleKey(s)
			if sampleSeen[key] {
				return nil, fail("duplicate sample %s", line)
			}
			sampleSeen[key] = true
			fams[i].Samples = append(fams[i].Samples, s)
		}
	}
	return fams, nil
}

func sampleKey(s Sample) string {
	names := make([]string, 0, len(s.Labels))
	for k := range s.Labels {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(s.Name)
	for _, k := range names {
		b.WriteByte(0)
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(s.Labels[k])
	}
	return b.String()
}

func parseSample(line string) (Sample, error) {
	s := Sample{Labels: map[string]string{}}
	i := strings.IndexAny(line, "{ ")
	if i < 0 {
		return s, errors.New("sample without value")
	}
	s.Name = line[:i]
	if !metricNameRE.MatchString(s.Name) {
		return s, fmt.Errorf("invalid metric name %q", s.Name)
	}
	rest := line[i:]
	if rest[0] == '{' {
		rest = rest[1:]
		for {
			if rest == "" {
				return s, errors.New("unterminated label list")
			}
			if rest[0] == '}' {
				rest = rest[1:]
				break
			}
			eq := strings.Index(rest, `="`)
			if eq < 0 {
				return s, errors.New(`label without ="value"`)
			}
			name := rest[:eq]
			if !labelNameRE.MatchString(name) {
				return s, fmt.Errorf("invalid label name %q", name)
			}
			if _, dup := s.Labels[name]; dup {
				return s, fmt.Errorf("label %s appears twice", name)
			}
			rest = rest[eq+2:]
			var val strings.Builder
			j, closed := 0, false
			for j < len(rest) && !closed {
				switch c := rest[j]; c {
				case '\\':
					if j+1 >= len(rest) {
						return s, errors.New("dangling backslash in label value")
					}
					switch rest[j+1] {
					case '\\':
						val.WriteByte('\\')
					case '"':
						val.WriteByte('"')
					case 'n':
						val.WriteByte('\n')
					default:
						return s, fmt.Errorf(`invalid escape \%c in label value`, rest[j+1])
					}
					j += 2
				case '"':
					closed = true
					j++
				default:
					val.WriteByte(c)
					j++
				}
			}
			if !closed {
				return s, errors.New("unterminated label value")
			}
			s.Labels[name] = val.String()
			rest = rest[j:]
			switch {
			case strings.HasPrefix(rest, ","):
				rest = rest[1:]
			case strings.HasPrefix(rest, "}"):
			default:
				return s, errors.New("expected , or } after label value")
			}
		}
	}
	fields := strings.Fields(rest)
	if len(fields) < 1 || len(fields) > 2 {
		return s, fmt.Errorf("expected value and optional timestamp, got %d fields", len(fields))
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return s, fmt.Errorf("invalid value %q", fields[0])
	}
	s.Value = v
	if len(fields) == 2 {
		ts, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return s, fmt.Errorf("invalid timestamp %q", fields[1])
		}
		s.TS = ts
	}
	return s, nil
}
