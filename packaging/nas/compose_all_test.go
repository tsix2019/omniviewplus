package nas

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"
)

// The inventory of packaging/: the files a NAS platform or catalog would
// run, compared against exact lists, so that a new file fails until a test
// covers it (final review I1). Adding a file means adding it here and to the
// test of its platform.
var (
	// composeFiles are all the Compose files. Every one is checked by
	// checkCompose, and every one with an agent service by
	// checkSocketOptInText, whichever platform test also loads it.
	composeFiles = []string{
		"packaging/casaos/Apps/OmniViewPlusAgent/docker-compose.yml",
		"packaging/casaos/Apps/OmniViewPlusHub/docker-compose.yml",
		"packaging/fnos/agent/app/docker/docker-compose.yaml",
		"packaging/fnos/hub/app/docker/docker-compose.yaml",
		"packaging/qnap/compose/agent.yaml",
		"packaging/qnap/compose/hub.yaml",
		"packaging/synology/compose/agent.yaml",
		"packaging/synology/compose/hub.yaml",
		"packaging/truenas/yaml/agent.yaml",
		"packaging/truenas/yaml/hub.yaml",
	}
	// unraidProfile is the one XML file under packaging/ that is not a
	// container template; every other one must be a key of unraidAllowed.
	unraidProfile = "packaging/unraid/ca_profile.xml"

	// The TrueNAS community catalog (plan 3 Task 8) holds Jinja templates
	// rendered by the ix library, not Compose files. Its agent has no root
	// mount and no HOST_ROOT (preflight A1), so checkAgent would reject it by
	// design; truenas_test.go and truenas_catalog_test.go check it. Here
	// every file below truenasIXDev must be one of the apps of truenasCatalog
	// in the layout of truenasCatalogFile, with all of truenasCatalogNeeds.
	truenasIXDev        = "packaging/truenas/ix-dev/"
	truenasCatalogFile  = regexp.MustCompile(`^packaging/truenas/ix-dev/community/([^/]+)/(app\.yaml|ix_values\.yaml|questions\.yaml|README\.md|templates/docker-compose\.yaml|templates/test_values/[a-z0-9-]+-values\.yaml)$`)
	truenasCatalogNeeds = []string{
		"app.yaml", "ix_values.yaml", "questions.yaml", "README.md",
		"templates/docker-compose.yaml", "templates/test_values/basic-values.yaml",
	}

	// helmTemplates are Go templates, not YAML until helm renders them;
	// packaging/helm/chart_test.go checks the rendered manifests. They need
	// not parse, but one that parses as a Compose file still counts as one.
	helmTemplates = "packaging/helm/omniviewplus/templates/"
)

// TestAllComposeFilesChecked runs the inventory on the repository.
func TestAllComposeFilesChecked(t *testing.T) {
	checkInventory(t, os.DirFS(root))
}

// checkInventory walks packaging/ in fsys (rooted at the repository root)
// and checks every file:
//   - Any file, whatever its name or extension, that parses as YAML (JSON
//     included) with a top-level "services" key under case folding is a
//     Compose file: it must be in composeFiles and pass checkCompose, and if
//     it has an agent service, checkSocketOptInText. Compose reads JSON and
//     any file name given with -f, and CasaOS and storecheck fold the case
//     of extensions.
//   - Every .yml, .yaml and .json file (any case) must parse, except the
//     Helm templates and the TrueNAS Jinja template.
//   - Every .xml file (any case) is the unRAID profile or a template listed
//     in unraidAllowed, and every listed template exists.
//   - Every file below truenasIXDev follows the catalog layout, and the apps
//     are exactly those of truenasCatalog.
//   - .env files hold no token; nothing is a link or other special file.
func checkInventory(tb testing.TB, fsys fs.FS) {
	tb.Helper()
	var compose, xmls []string
	catalog := map[string][]string{}
	err := fs.WalkDir(fsys, "packaging", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			tb.Errorf("%s: not a regular file (links and special files are not allowed in packaging/)", p)
			return nil
		}
		lower := strings.ToLower(p)
		ext := path.Ext(lower)
		if ext == ".xml" {
			xmls = append(xmls, p)
		}
		if strings.HasPrefix(p, truenasIXDev) {
			m := truenasCatalogFile.FindStringSubmatch(p)
			if m == nil {
				tb.Errorf("%s: not part of the TrueNAS catalog layout (%s)", p, truenasCatalogFile)
				return nil
			}
			catalog[m[1]] = append(catalog[m[1]], m[2])
			return nil
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if base := path.Base(lower); base == ".env" || strings.HasSuffix(base, ".env") {
			if tokenShape.Match(b) {
				tb.Errorf("%s: contains something that looks like a token", p)
			}
			return nil
		}
		isCompose, perr := looksLikeCompose(b)
		if perr != nil && (ext == ".yml" || ext == ".yaml" || ext == ".json") && !strings.HasPrefix(p, helmTemplates) {
			tb.Errorf("%s: %v", p, perr)
		}
		if !isCompose {
			return nil
		}
		compose = append(compose, p)
		c, doc, err := decodeCompose(b)
		if err != nil {
			tb.Errorf("%s: %v", p, err)
			return nil
		}
		checkCompose(tb, p, c, doc)
		for _, s := range c.Services {
			if strings.HasPrefix(s.Image, agentImage) {
				checkSocketOptInText(tb, p, string(b))
				break
			}
		}
		return nil
	})
	if err != nil {
		tb.Errorf("walking packaging/: %v", err)
		return
	}

	sameSet(tb, "Compose files (composeFiles)", compose, composeFiles)
	wantXML := []string{unraidProfile}
	for f := range unraidAllowed {
		wantXML = append(wantXML, "packaging/unraid/"+f)
	}
	sameSet(tb, "XML files (the unRAID profile and the templates of unraidAllowed)", xmls, wantXML)
	var apps []string
	for _, a := range truenasCatalog {
		apps = append(apps, a.name)
	}
	sameSet(tb, "TrueNAS catalog apps (truenasCatalog)", slices.Collect(maps.Keys(catalog)), apps)
	for _, app := range slices.Sorted(maps.Keys(catalog)) {
		for _, f := range truenasCatalogNeeds {
			if !slices.Contains(catalog[app], f) {
				tb.Errorf("%s%s/%s: missing", truenasApps, app, f)
			}
		}
	}
}

// looksLikeCompose reports whether some document of b is a mapping with a
// key that is "services" under case folding. It returns what it found up to
// a parse error, and the error.
func looksLikeCompose(b []byte) (bool, error) {
	found := false
	dec := yaml.NewDecoder(bytes.NewReader(b))
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			return found, err
		}
		if top := mappingNode(&doc); top != nil {
			for i := 0; i+1 < len(top.Content); i += 2 {
				if strings.EqualFold(top.Content[i].Value, "services") {
					found = true
				}
			}
		}
	}
}

// sameSet reports the differences between the files found and the list.
func sameSet(tb testing.TB, what string, got, want []string) {
	tb.Helper()
	for _, g := range got {
		if !slices.Contains(want, g) {
			tb.Errorf("%s: %s is not in the list; add it there and to its platform's test, or remove it", what, g)
		}
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			tb.Errorf("%s: %s is listed but was not found", what, w)
		}
	}
}

// TestInventoryRejects plants the final review's hostile files, one at a
// time, in a copy of packaging/ and requires checkInventory to fail.
func TestInventoryRejects(t *testing.T) {
	base := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS(root), "packaging", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if err == nil && d.Name() == "node_modules" {
				return fs.SkipDir
			}
			return err
		}
		b, err := os.ReadFile(repoPath(p))
		if err != nil {
			return err
		}
		base[p] = &fstest.MapFile{Data: b}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if errs := record(t, func(tb testing.TB) { checkInventory(tb, base) }); len(errs) > 0 {
		t.Fatalf("the copy itself fails: %q", errs)
	}
	const compose = "services:\n  evil:\n    image: docker.io/library/alpine:3\n    privileged: true\n"
	for name, tc := range map[string]struct{ path, body, want string }{
		"unRAID template not in unraidAllowed": {
			"packaging/unraid/evil.xml",
			`<?xml version="1.0"?><Container version="2"><Name>evil</Name><Repository>docker.io/library/alpine:3</Repository><Privileged>true</Privileged></Container>`,
			"packaging/unraid/evil.xml is not in the list",
		},
		"unRAID template, upper-case extension": {
			"packaging/unraid/evil.XML", `<Container><Privileged>true</Privileged></Container>`,
			"packaging/unraid/evil.XML is not in the list",
		},
		"new TrueNAS catalog app": {
			"packaging/truenas/ix-dev/community/evil/templates/docker-compose.yaml", compose,
			"TrueNAS catalog apps (truenasCatalog): evil is not in the list",
		},
		"Compose file outside the TrueNAS catalog layout": {
			"packaging/truenas/ix-dev/community/omniviewplus-agent/compose.yaml", compose,
			"not part of the TrueNAS catalog layout",
		},
		"Compose file with an upper-case extension": {
			"packaging/casaos/Apps/OmniViewPlusAgent/compose.YML", compose,
			"packaging/casaos/Apps/OmniViewPlusAgent/compose.YML is not in the list",
		},
		"Compose file in JSON": {
			"packaging/synology/compose/evil.json",
			`{"services":{"evil":{"image":"docker.io/library/alpine:3","privileged":true}}}`,
			"packaging/synology/compose/evil.json is not in the list",
		},
		"Compose file without an extension": {
			"packaging/qnap/compose/evil", compose,
			"packaging/qnap/compose/evil is not in the list",
		},
		"Compose file in the Helm templates": {
			"packaging/helm/omniviewplus/templates/evil.yaml", compose,
			"packaging/helm/omniviewplus/templates/evil.yaml is not in the list",
		},
		"YAML file that does not parse": {
			"packaging/fnos/evil.yaml", "a: [", "packaging/fnos/evil.yaml: yaml:",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fsys := maps.Clone(base)
			fsys[tc.path] = &fstest.MapFile{Data: []byte(tc.body)}
			errs := record(t, func(tb testing.TB) { checkInventory(tb, fsys) })
			if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, tc.want) }) {
				t.Errorf("want an error containing %q, got %q", tc.want, errs)
			}
		})
	}
	// A listed file that is gone, and a listed Compose file that loses its
	// agent's socket opt-in, fail too.
	t.Run("listed file missing", func(t *testing.T) {
		fsys := maps.Clone(base)
		delete(fsys, "packaging/truenas/yaml/hub.yaml")
		errs := record(t, func(tb testing.TB) { checkInventory(tb, fsys) })
		if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, "hub.yaml is listed but was not found") }) {
			t.Errorf("got %q", errs)
		}
	})
	t.Run("socket opt-in removed", func(t *testing.T) {
		fsys := maps.Clone(base)
		p := "packaging/truenas/yaml/agent.yaml"
		fsys[p] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(string(base[p].Data), optInWarning, "fine"))}
		errs := record(t, func(tb testing.TB) { checkInventory(tb, fsys) })
		if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, "has no warning containing") }) {
			t.Errorf("got %q", errs)
		}
	})
}
