package clients_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Only hub/clients (operators and above) may read per-client data from the
// store. Every other consumer (MCP, Prometheus, status pages, reports,
// attention, dashboards, streams) goes through the generic store readers,
// which deny client.* series and the "clients" inventory kind; Task 5 and the
// tests in privacy_test.go prove that.
//
// Scope and limits of this guard:
//   - It looks at non-test Go files under hub/ (and the rest of the module's
//     Go code) outside hub/store and hub/clients. _test.go files are exempt:
//     the store and ingest tests call the readers to seed and inspect data.
//   - It is syntactic. It flags every selector named ClientLatest,
//     ClientRange or ClientSnapshot, which covers calls, method values
//     (f := st.ClientLatest), method expressions ((*store.Store).ClientLatest)
//     and aliases of the store type, plus interface methods or string
//     literals carrying those names (reflection). It cannot see a value
//     reached through a differently named wrapper written in hub/store.
//   - It cannot see SQL inside hub/store. New queries there must exclude
//     client.* metrics and the clients inventory kind on their own; review
//     them with Task 5's default-deny helpers in mind. Outside hub/store it
//     does flag SQL string literals that read samples, series or
//     device_inventory, and the store exposes no raw database handle.
//
// Exports: the only user-facing export of stored data is the database backup
// (GET /api/v1/system/backups/{name}, admin only) and its S3 upload
// (hub/backups3, hub/maintenance). Both are a VACUUM INTO copy of the whole
// database, so they naturally contain client series and the clients
// inventory; that is a deliberate property of a backup (restore must be
// complete) and is why backups are admin-only. No other export, metrics
// endpoint, status page or MCP tool includes client data.
var clientReaders = map[string]bool{
	"ClientLatest":   true,
	"ClientRange":    true,
	"ClientSnapshot": true,
}

// rawClientSQL matches SQL that reads or writes the sample tables
// (samples_raw, samples_1m, samples_1h), series or device_inventory. The
// suffixes are spelled out: "_" is a word character, so a bare "samples\b"
// would never match the real tables.
var rawClientSQL = regexp.MustCompile(`(?is)\b(from|join|into|update|delete\s+from)\s+(samples(?:_raw|_1m|_1h)?|series|device_inventory)\b`)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repository root not found at %s", root)
	}
	return root
}

// guardViolations parses every non-test Go file under root outside the
// allowed directories and returns one message per offending node.
func guardViolations(root string, allowedDirs []string, sqlAllowed []string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "web", "mobile", "site", "dist", "vendor", ".claude", ".superpowers":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		in := func(dirs []string) bool {
			for _, a := range dirs {
				if strings.HasPrefix(path, filepath.Join(root, a)+string(filepath.Separator)) {
					return true
				}
			}
			return false
		}
		checkReaders := !in(allowedDirs)
		checkSQL := !in(sqlAllowed)
		if !checkReaders && !checkSQL {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if checkReaders && clientReaders[x.Sel.Name] {
					out = append(out, fset.Position(x.Sel.Pos()).String()+": "+rel+" uses "+x.Sel.Name)
				}
			case *ast.Field:
				// interface method declarations
				for _, nm := range x.Names {
					if checkReaders && clientReaders[nm.Name] {
						out = append(out, fset.Position(nm.Pos()).String()+": "+rel+" declares "+nm.Name)
					}
				}
			case *ast.FuncDecl:
				if checkReaders && clientReaders[x.Name.Name] {
					out = append(out, fset.Position(x.Name.Pos()).String()+": "+rel+" defines "+x.Name.Name)
				}
			case *ast.BasicLit:
				if x.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(x.Value)
				if err != nil {
					return true
				}
				if checkReaders && clientReaders[s] {
					out = append(out, fset.Position(x.Pos()).String()+": "+rel+" names "+s+" in a string")
				}
				if checkSQL && rawClientSQL.MatchString(s) {
					out = append(out, fset.Position(x.Pos()).String()+": "+rel+" has raw SQL on samples/series/device_inventory outside hub/store")
				}
			}
			return true
		})
		return nil
	})
	return out, err
}

func TestOnlyHubClientsReadsClientData(t *testing.T) {
	root := repoRoot(t)
	v, err := guardViolations(root, []string{"hub/clients", "hub/store"}, []string{"hub/store"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range v {
		t.Errorf("%s; only hub/clients may read per-client data and only hub/store may query its tables", m)
	}
}

// The guard must actually catch each way of reaching the readers.
func TestGuardCatchesAliasesAndRawSQL(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "hub", "other"), 0o700); err != nil {
		t.Fatal(err)
	}
	src := `package other

import "context"

type S struct{}

func (S) ClientLatest(context.Context) {}

func f(s S) {
	g := s.ClientLatest      // method value
	h := S.ClientRange       // method expression
	_ = g
	_ = h
	_ = "SELECT avg FROM samples_1h WHERE series_id IN (1)"
	_ = "INSERT INTO samples_raw (series_id) VALUES (1)"
	_ = "DELETE FROM samples_1m WHERE ts < 1"
	_ = "select * from device_inventory"
	_ = "SELECT 1 FROM samples_archive" // not a table of the hub
	_ = "ClientSnapshot"
}

type I interface{ ClientSnapshot() }
`
	if err := os.WriteFile(filepath.Join(dir, "hub", "other", "a.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	// A _test.go file is exempt.
	if err := os.WriteFile(filepath.Join(dir, "hub", "other", "a_test.go"), []byte("package other\nfunc t(s S){ s.ClientLatest(nil) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := guardViolations(dir, []string{"hub/clients", "hub/store"}, []string{"hub/store"})
	if err != nil {
		t.Fatal(err)
	}
	// defines ClientLatest, 2 selectors, 4 SQL literals, 1 string, 1 interface method.
	if len(v) != 9 {
		t.Fatalf("want 9 violations, got %d:\n%s", len(v), strings.Join(v, "\n"))
	}
	for _, m := range v {
		if strings.Contains(m, "a_test.go") {
			t.Errorf("test file flagged: %s", m)
		}
	}
}
