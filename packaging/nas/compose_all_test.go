package nas

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// composeExempt are directories under packaging/ whose YAML files are not
// Compose files for checkCompose, each with the reason.
var composeExempt = map[string]string{
	// The TrueNAS community catalog (plan 3 Task 8): Jinja templates rendered
	// by the ix library, not Compose files. Its agent has no root mount and
	// no HOST_ROOT (preflight A1), so checkAgent would reject it by design;
	// Task 8 checks the catalog with its own tests.
	"packaging/truenas/ix-dev/": "TrueNAS catalog (Jinja), checked by Task 8's tests",
	// The Helm chart's templates (plan 4 Tasks 2 and 3): Go templates, not
	// YAML until helm renders them. packaging/helm/chart_test.go checks the
	// rendered manifests; Chart.yaml, values.yaml and ci/ are still parsed.
	"packaging/helm/omniviewplus/templates/": "Helm templates, rendered and checked by packaging/helm's tests",
}

// TestAllComposeFilesChecked runs loadCompose, and so checkCompose, on every
// Compose file under packaging/, found by walking the tree: a new file is
// checked even if its task's test does not load it. Every other YAML file
// must still parse. Repository *.env files are scanned for tokens.
func TestAllComposeFilesChecked(t *testing.T) {
	checked := 0
	err := filepath.WalkDir(repoPath("packaging"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if _, ok := composeExempt[rel+"/"]; ok {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if name == ".env" || strings.HasSuffix(name, ".env") {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if tokenShape.Match(b) {
				t.Errorf("%s: contains something that looks like a token", rel)
			}
			return nil
		}
		if ext := filepath.Ext(name); ext != ".yml" && ext != ".yaml" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// Any document of the file with a services key makes it a Compose
		// file (loadCompose then rejects the extra documents).
		isCompose := false
		dec := yaml.NewDecoder(bytes.NewReader(b))
		for {
			var v any
			err := dec.Decode(&v)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Errorf("%s: %v", rel, err)
				return nil
			}
			if top, ok := v.(map[string]any); ok && hasKey(top, "services") {
				isCompose = true
			}
		}
		if !isCompose {
			return nil
		}
		checked++
		t.Run(rel, func(t *testing.T) { loadCompose(t, rel) })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The two Synology files exist since Task 2; fewer means the walk broke.
	if checked < 2 {
		t.Errorf("checked %d Compose files, want at least 2", checked)
	}
}

func hasKey(m map[string]any, k string) bool {
	_, ok := m[k]
	return ok
}
