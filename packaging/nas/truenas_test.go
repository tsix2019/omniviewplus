package nas

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TrueNAS SCALE (plan 3 Task 8): the "Install via YAML" files in
// packaging/truenas/yaml, which go through the shared Compose checks like
// every Compose file, and the two community catalog apps in
// packaging/truenas/ix-dev/community, which are Jinja templates for the
// truenas/apps library and are exempt from TestAllComposeFilesChecked. The
// catalog is checked here statically: its YAML files are parsed, and the
// template's statements are parsed and held to decision P3-g (rendering it
// needs the catalog's own ci.py, which runs in CI only, decision P3-j).

const (
	truenasYAML = "packaging/truenas/yaml/"
	truenasApps = "packaging/truenas/ix-dev/community/"
	// truenasLib is the newest library of truenas/apps (library/2.3.23,
	// checked 2026-12-13).
	truenasLib = "2.3.23"
)

// truenasTypedEnv are the agent variables the user types into the TrueNAS
// file before pasting it. TrueNAS does not interpolate ${...} from an .env
// file (there is none; a ${VAR:?...} reference fails the install), so the
// TrueNAS file has empty literal values where the Synology file has
// references. Everything else is the same.
var truenasTypedEnv = []string{"OVP_HUB", "OVP_TOKEN", "OVP_ENROLL_TOKEN", "OVP_NAME"}

func TestTrueNASYAMLMatchesSynology(t *testing.T) {
	for _, name := range []string{"hub.yaml", "agent.yaml"} {
		tn := loadCompose(t, truenasYAML+name)
		s := loadCompose(t, "packaging/synology/compose/"+name)
		if name == "agent.yaml" {
			a := tn.Services["agent"]
			for _, k := range truenasTypedEnv {
				if v, ok := a.Environment[k]; !ok || v != "" {
					t.Errorf("%s: %s = %q (listed %v), want listed and empty", name, k, v, ok)
				}
			}
			// Compare the rest with the Synology service.
			sa := s.Services["agent"]
			env := maps.Clone(sa.Environment)
			for _, k := range truenasTypedEnv {
				env[k] = ""
			}
			sa.Environment = env
			s.Services = map[string]composeService{"agent": sa}
			checkSocketOptIn(t, truenasYAML+name)
		}
		if !reflect.DeepEqual(tn.Services, s.Services) || !reflect.DeepEqual(tn.Volumes, s.Volumes) {
			t.Errorf("%s%s differs from the Synology file of the same name (only comments and %v may differ)", truenasYAML, name, truenasTypedEnv)
		}
	}
}

// TestTrueNASYAMLNoInterpolation: TrueNAS runs the pasted file with
// "docker compose" from its middleware, without an .env file, so a ${VAR}
// would quietly become empty and ${VAR:?msg} would fail the install. No value
// in the files may contain "$" (comments may: the socket opt-in uses
// ${DOCKER_GID:-999}, which resolves to its default).
func TestTrueNASYAMLNoInterpolation(t *testing.T) {
	for _, name := range []string{"hub.yaml", "agent.yaml"} {
		_, doc, err := decodeCompose(readRepoFile(t, truenasYAML+name))
		if err != nil {
			t.Fatal(err)
		}
		walkScalars(doc, func(v string) {
			if strings.Contains(v, "$") {
				t.Errorf("%s: value %q contains $; TrueNAS has no .env file to interpolate from", name, v)
			}
		})
	}
	text := string(readRepoFile(t, truenasYAML+"agent.yaml"))
	if !strings.Contains(text, `"${DOCKER_GID:-999}"`) {
		t.Error("agent.yaml: the socket opt-in must use \"${DOCKER_GID:-999}\" (999 is the docker group the TrueNAS library uses)")
	}
}

func loadYAML(t *testing.T, rel string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal(readRepoFile(t, rel), &m); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return m
}

// question is one entry of questions.yaml (recursively, the attrs of a
// dict schema).
type question struct {
	Variable string `yaml:"variable"`
	Label    string `yaml:"label"`
	Group    string `yaml:"group"`
	Desc     string `yaml:"description"`
	Schema   struct {
		Type     string     `yaml:"type"`
		Default  any        `yaml:"default"`
		Required bool       `yaml:"required"`
		Private  bool       `yaml:"private"`
		Attrs    []question `yaml:"attrs"`
		Items    []question `yaml:"items"`
	} `yaml:"schema"`
}

type questionsFile struct {
	Groups    []struct{ Name, Description string } `yaml:"groups"`
	Questions []question                           `yaml:"questions"`
}

func loadQuestions(t *testing.T, app string) questionsFile {
	t.Helper()
	var q questionsFile
	if err := yaml.Unmarshal(readRepoFile(t, truenasApps+app+"/questions.yaml"), &q); err != nil {
		t.Fatalf("%s/questions.yaml: %v", app, err)
	}
	return q
}

// questionPaths returns every variable path of dict schemas
// ("network.web_port.port_number") with its question.
func questionPaths(qs []question, prefix string, out map[string]question) {
	for _, q := range qs {
		p := prefix + q.Variable
		out[p] = q
		questionPaths(q.Schema.Attrs, p+".", out)
	}
}

// valuePaths returns every key path of a YAML mapping.
func valuePaths(m map[string]any, prefix string, out map[string]bool) {
	for k, v := range m {
		out[prefix+k] = true
		if sub, ok := v.(map[string]any); ok {
			valuePaths(sub, prefix+k+".", out)
		}
	}
}

type truenasApp struct {
	name      string
	vars      []string // top-level variables of questions.yaml, in order
	container string   // consts key of the main container's name
}

var truenasCatalog = []truenasApp{
	{"omniviewplus-hub", []string{"omniviewplus_hub", "run_as", "network", "storage", "labels", "resources"}, "hub_container_name"},
	{"omniviewplus-agent", []string{"omniviewplus_agent", "storage", "labels", "resources"}, "agent_container_name"},
}

func TestTrueNASCatalogFiles(t *testing.T) {
	for _, app := range truenasCatalog {
		dir := truenasApps + app.name + "/"
		meta := loadYAML(t, dir+"app.yaml")
		for key, want := range map[string]any{"name": app.name, "train": "community", "lib_version": truenasLib, "lib_version_hash": "", "app_version": "0.0.0"} {
			if meta[key] != want {
				t.Errorf("%s/app.yaml: %s = %v, want %v", app.name, key, meta[key], want)
			}
		}
		for _, key := range []string{"title", "description", "home", "categories", "keywords", "sources", "maintainers", "changelog_url", "date_added", "version"} {
			if meta[key] == nil {
				t.Errorf("%s/app.yaml: %s missing", app.name, key)
			}
		}
		if icon, _ := meta["icon"].(string); !strings.HasPrefix(icon, rawBase) {
			t.Errorf("%s/app.yaml: icon %q", app.name, icon)
		} else if _, err := os.Stat(repoPath(strings.TrimPrefix(icon, rawBase))); err != nil {
			t.Errorf("%s/app.yaml: %v", app.name, err)
		}

		values := loadYAML(t, dir+"ix_values.yaml")
		images, _ := values["images"].(map[string]any)
		img, _ := images["image"].(map[string]any)
		if img["repository"] != "ghcr.io/tsix2019/"+app.name || img["tag"] != "0.0.0" {
			t.Errorf("%s/ix_values.yaml: image %v", app.name, img)
		}
		for key := range images {
			if !strings.HasSuffix(key, "image") {
				t.Errorf("%s/ix_values.yaml: image key %q must end with \"image\"", app.name, key)
			}
		}
		consts, _ := values["consts"].(map[string]any)
		if consts[app.container] != app.name {
			t.Errorf("%s/ix_values.yaml: consts.%s = %v", app.name, app.container, consts[app.container])
		}
		// Only images and consts: other top-level keys could act as defaults
		// for the questions (how TrueNAS merges ix_values.yaml with the user's
		// values is not verified), and checkValueRefs treats every ix_values
		// path as defined.
		if got := slices.Sorted(maps.Keys(values)); !slices.Equal(got, []string{"consts", "images"}) {
			t.Errorf("%s/ix_values.yaml: top-level keys %v, want [consts images]", app.name, got)
		}
		if got, want := slices.Sorted(maps.Keys(consts)), slices.Sorted(slices.Values([]string{app.container, "perms_container_name"})); !slices.Equal(got, want) {
			t.Errorf("%s/ix_values.yaml: consts %v, want %v", app.name, got, want)
		}
		if got, want := slices.Sorted(maps.Keys(images)), []string{"container_utils_image", "image"}; !slices.Equal(got, want) {
			t.Errorf("%s/ix_values.yaml: images %v, want %v", app.name, got, want)
		}

		q := loadQuestions(t, app.name)
		var groups, vars []string
		for _, g := range q.Groups {
			groups = append(groups, g.Name)
		}
		for _, v := range q.Questions {
			if !slices.Contains(groups, v.Group) {
				t.Errorf("%s/questions.yaml: %s is in the undeclared group %q", app.name, v.Variable, v.Group)
			}
			vars = append(vars, v.Variable)
		}
		if !slices.Equal(vars, app.vars) {
			t.Errorf("%s/questions.yaml: variables %v, want %v", app.name, vars, app.vars)
		}
		paths := map[string]question{}
		questionPaths(q.Questions, "", paths)
		// Secrets: private, no default; labels may only name this container.
		for p, qq := range paths {
			last := p[strings.LastIndex(p, ".")+1:]
			if strings.Contains(last, "token") || strings.Contains(last, "password") || strings.Contains(last, "secret") {
				if !qq.Schema.Private || qq.Schema.Default != "" {
					t.Errorf("%s/questions.yaml: %s must be private with an empty default", app.name, p)
				}
			}
		}
		if !strings.Contains(string(readRepoFile(t, dir+"questions.yaml")), "- value: "+app.name+"\n") {
			t.Errorf("%s/questions.yaml: the labels enum must name the container %s", app.name, app.name)
		}

		// Test values: every file covers every variable except labels, and
		// holds no token.
		entries, err := os.ReadDir(repoPath(dir + "templates/test_values"))
		if err != nil {
			t.Fatal(err)
		}
		var files []string
		for _, e := range entries {
			files = append(files, e.Name())
		}
		if !slices.Contains(files, "basic-values.yaml") {
			t.Errorf("%s: templates/test_values/basic-values.yaml is required", app.name)
		}
		for _, f := range files {
			raw := readRepoFile(t, dir+"templates/test_values/"+f)
			if tokenShape.Match(raw) {
				t.Errorf("%s/%s: looks like a token", app.name, f)
			}
			test := loadYAML(t, dir+"templates/test_values/"+f)
			for _, v := range app.vars {
				if _, ok := test[v]; !ok && v != "labels" {
					t.Errorf("%s/%s lacks %s", app.name, f, v)
				}
			}
		}
		for _, f := range []string{"README.md", "templates/docker-compose.yaml"} {
			if _, err := os.Stat(repoPath(dir + f)); err != nil {
				t.Error(err)
			}
		}
		// Generated by the catalog's tooling, never committed (CONTRIBUTIONS.md).
		for _, f := range []string{"item.yaml", "templates/library"} {
			if _, err := os.Stat(repoPath(dir + f)); err == nil {
				t.Errorf("%s/%s is generated by the catalog tooling; do not commit it", app.name, f)
			}
		}
	}
}
