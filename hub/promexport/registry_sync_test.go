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

// protoMetricNames parses ../../proto/metrics (without tests) and returns the
// value of every exported string constant shaped like a metric name.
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
					if !name.IsExported() || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, err := strconv.Unquote(lit.Value)
					if err == nil && metricName.MatchString(v) {
						out[v] = name.Name
					}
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
