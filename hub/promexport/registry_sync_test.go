package promexport

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// metricName is the shape of a metric name constant in proto/metrics.
var metricName = regexp.MustCompile(`^[a-z][a-z0-9_.]*$`)

// modelLimits are the constants of proto/metrics that are not metric names.
// Any other constant must be a metric name; a new limit is added here.
var modelLimits = map[string]bool{"MaxLabelLen": true, "MaxSeriesPerDevice": true, "MaxCPUCores": true, "MaxClientsPerDevice": true}

// protoMetricNames parses ../../proto/metrics (without tests) and returns
// every metric name constant by value. Every constant except modelLimits
// must be a plain string literal shaped like a metric name; anything else
// (an expression, a typed or implicit value, another shape) fails the test
// rather than being skipped, so no metric can slip past the check.
func protoMetricNames(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "proto", "metrics", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no proto/metrics sources: %v", err)
	}
	fset := token.NewFileSet()
	out := map[string]string{} // value -> constant name
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if modelLimits[name.Name] {
						continue
					}
					pos := fset.Position(name.Pos())
					if vs.Type != nil || i >= len(vs.Values) {
						t.Errorf("%s: constant %s is not a plain string literal; make it one, or list it in modelLimits", pos, name.Name)
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						t.Errorf("%s: constant %s is not a plain string literal; make it one, or list it in modelLimits", pos, name.Name)
						continue
					}
					v, err := strconv.Unquote(lit.Value)
					if err != nil || !metricName.MatchString(v) {
						t.Errorf("%s: constant %s = %s does not match %s", pos, name.Name, lit.Value, metricName)
						continue
					}
					if other, dup := out[v]; dup {
						t.Errorf("%s: constants %s and %s both name %q", pos, other, name.Name, v)
					}
					out[v] = name.Name
				}
			}
		}
	}
	return out
}

// Every metric name constant of proto/metrics is in registryNames, and
// registryNames holds nothing else, so a new metric cannot be exported
// without its HELP text.
func TestRegistryMatchesProtoMetrics(t *testing.T) {
	proto := protoMetricNames(t)
	reg := map[string]bool{}
	for _, n := range registryNames() {
		reg[n] = true
	}
	var missing, extra []string
	for v, c := range proto {
		// Per-client router metrics (client.*) are private and never
		// exported; the registry must not list them (checked below).
		if strings.HasPrefix(v, "client.") {
			if reg[v] {
				extra = append(extra, v+" (per-client metrics must not be exported)")
			}
			delete(reg, v)
			continue
		}
		if !reg[v] {
			missing = append(missing, "metrics."+c+" ("+v+")")
		}
	}
	for v := range reg {
		if _, ok := proto[v]; !ok {
			extra = append(extra, v)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("registryNames() and proto/metrics differ: add the new name to hub/promexport/registry.go\n"+
			"missing from the registry: %v\nnot in proto/metrics: %v", missing, extra)
	}
}
