package nas

import (
	"maps"
	"os"
	"reflect"
	"regexp"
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

// jinjaTag matches a Jinja statement, expression or comment.
var jinjaTag = regexp.MustCompile(`(?s)\{%[-+]?\s*(.*?)\s*-?%\}|\{\{-?\s*(.*?)\s*-?\}\}|\{#.*?#\}`)

// jinjaCall is a "do" statement that calls a library method.
var jinjaCall = regexp.MustCompile(`^do ([a-z_0-9]+)\.([a-z_.]+)\((.*)\)$`)

// truenasMethods are the library calls (library/2.3.23) a do statement may
// make. Everything else fails, among them set_privileged, add_caps,
// add_security_opt, remove_security_opt, add_device(s), set_ipc_mode,
// add_group, set_command and set_entrypoint.
var truenasMethods = []string{
	"set_user", "set_network_mode", "set_pid_mode",
	"healthcheck.set_test", "healthcheck.disable",
	"environment.add_env", "environment.add_user_envs",
	"add_port", "add_storage", "add_docker_socket",
	"add_or_skip_action", "activate", "depends.add_dependency",
	"portals.add", "notes.declare_risk",
}

// truenasOtherCalls are the other calls a statement may contain: the
// renderer, a container, the permissions helper and its has_actions(), and
// the format filter.
var truenasOtherCalls = []string{"base.render.Render", "add_container", "deps.perms", "has_actions", "format"}

// anyCall finds every call in a statement, also with spaces around the dots
// or before the parenthesis: the dotted name before "(".
var anyCall = regexp.MustCompile(`([A-Za-z_]\w*(?:\s*\.\s*[A-Za-z_]\w*)*)\s*\(`)

// stringSubscript is an item lookup with a string key (c1["set_privileged"]),
// which reaches any method without a dotted call.
var stringSubscript = regexp.MustCompile(`\[\s*["']`)

// identToken is one identifier, also inside a string literal.
var identToken = regexp.MustCompile(`[A-Za-z_]\w*`)

// forbiddenToken is any identifier that names a privilege setter or a way
// around the call checks, wherever it appears in a statement (as a call, an
// attribute, a string key or an attr() argument).
var forbiddenToken = regexp.MustCompile(`(?i)privileged|^caps?$|_caps?$|cap_add|cap_drop|security|device|ipc|sysctl|cgroup|add_group|userns|command|entrypoint|^attr$|getattr|__`)

type jinjaStmt struct {
	text  string
	conds []string // enclosing if conditions
	loops []string // enclosing for statements
}

// parseTemplate returns the statements of a catalog template, each with the
// if conditions and for loops it sits in, and checks the template's shape:
// only set, do, if/endif and for/endfor statements, and exactly one
// expression, the final {{ tpl.render() | tojson }}.
func parseTemplate(t *testing.T, rel string) []jinjaStmt {
	t.Helper()
	return parseTemplateText(t, rel, string(readRepoFile(t, rel)))
}

func parseTemplateText(t testing.TB, rel, text string) []jinjaStmt {
	t.Helper()
	var stmts []jinjaStmt
	var conds, loops []string
	exprs := 0
	rest := jinjaTag.ReplaceAllStringFunc(text, func(tag string) string {
		m := jinjaTag.FindStringSubmatch(tag)
		switch {
		case m[2] != "":
			exprs++
			if m[2] != "tpl.render() | tojson" {
				t.Errorf("%s: expression {{ %s }}; only {{ tpl.render() | tojson }} is allowed", rel, m[2])
			}
		case m[1] != "":
			s := m[1]
			word, arg, _ := strings.Cut(s, " ")
			switch word {
			case "if":
				conds = append(conds, arg)
			case "endif":
				if len(conds) == 0 {
					t.Errorf("%s: endif without if", rel)
				} else {
					conds = conds[:len(conds)-1]
				}
			case "for":
				loops = append(loops, s)
			case "endfor":
				if len(loops) == 0 {
					t.Errorf("%s: endfor without for", rel)
				} else {
					loops = loops[:len(loops)-1]
				}
			case "set", "do":
			default:
				t.Errorf("%s: statement {%% %s %%} is not allowed", rel, s)
			}
			stmts = append(stmts, jinjaStmt{s, slices.Clone(conds), slices.Clone(loops)})
		}
		return ""
	})
	if len(conds) != 0 || len(loops) != 0 {
		t.Errorf("%s: unclosed if or for", rel)
	}
	if exprs != 1 || !strings.HasSuffix(strings.TrimSpace(text), "{{ tpl.render() | tojson }}") {
		t.Errorf("%s: must end with the only expression {{ tpl.render() | tojson }}", rel)
	}
	if strings.TrimSpace(rest) != "" {
		t.Errorf("%s: text outside Jinja tags: %q", rel, strings.TrimSpace(rest))
	}
	return stmts
}

// storagePolicy is what a catalog template may mount.
type storagePolicy struct {
	// keys maps values.storage.<key> to the container path it is mounted on.
	keys map[string]string
	// hostPaths maps a container path to the host path mounted read-only on
	// it, as a literal host_path dict. No other host path may appear.
	hostPaths map[string]string
	// loop allows the hub's "for store in values.storage.additional_storage"
	// loop, in which store is mounted on store.mount_path.
	loop bool
}

const additionalStorageLoop = "for store in values.storage.additional_storage"

var (
	storageArgs   = regexp.MustCompile(`^"([^"]+)", (.+)$`)
	hostPathDict  = regexp.MustCompile(`^\{"type": "host_path", "read_only": true, "host_path_config": \{"path": "([^"]+)"\}\}$`)
	storageKeyArg = regexp.MustCompile(`^values\.storage\.([a-z_]+)$`)
)

// calls returns the library calls of a template, keyed by method, with their
// argument text and conditions. It fails on any call outside truenasMethods
// and truenasOtherCalls, on string subscripts and forbidden identifiers in
// any statement, and on storage that storagePolicy does not allow: every
// add_storage mounts an allowed values.storage key, an allowed literal
// read-only host path, or the store of the hub's loop, and "host_path"
// appears nowhere else.
func calls(t testing.TB, rel string, stmts []jinjaStmt, p storagePolicy) map[string][]jinjaStmt {
	t.Helper()
	out := map[string][]jinjaStmt{}
	for _, s := range stmts {
		for _, m := range anyCall.FindAllStringSubmatch(s.text, -1) {
			name := strings.Join(strings.Fields(m[1]), "")
			if _, method, ok := strings.Cut(name, "."); ok {
				name = method
			}
			if !slices.Contains(truenasMethods, name) && !slices.Contains(truenasOtherCalls, name) {
				t.Errorf("%s: %s() is not allowed in the catalog templates", rel, name)
			}
		}
		if stringSubscript.MatchString(s.text) {
			t.Errorf("%s: {%% %s %%}: subscripts with a string key are not allowed", rel, s.text)
		}
		for _, tok := range identToken.FindAllString(s.text, -1) {
			if forbiddenToken.MatchString(tok) {
				t.Errorf("%s: {%% %s %%}: %q is not allowed in the catalog templates", rel, s.text, tok)
			}
		}
		for _, l := range s.loops {
			if !p.loop || l != additionalStorageLoop {
				t.Errorf("%s: {%% %s %%} is not allowed", rel, l)
			}
		}
		allowedHostPath := false
		if m := jinjaCall.FindStringSubmatch(s.text); m != nil && m[2] == "add_storage" {
			allowedHostPath = checkStorageCall(t, rel, m[3], s, p)
		}
		if strings.Contains(s.text, "host_path") && !allowedHostPath {
			t.Errorf("%s: {%% %s %%}: host paths are allowed only as literal, read-only add_storage arguments", rel, s.text)
		}
		if !strings.HasPrefix(s.text, "do ") {
			continue
		}
		m := jinjaCall.FindStringSubmatch(s.text)
		if m == nil {
			t.Errorf("%s: {%% %s %%} is not a library call", rel, s.text)
			continue
		}
		if !slices.Contains(truenasMethods, m[2]) {
			t.Errorf("%s: %s() is not allowed in the catalog templates", rel, m[2])
		}
		out[m[2]] = append(out[m[2]], jinjaStmt{m[3], s.conds, s.loops})
	}
	return out
}

// checkStorageCall checks the arguments of one add_storage call against p
// and reports whether it is an allowed literal host path.
func checkStorageCall(t testing.TB, rel, args string, s jinjaStmt, p storagePolicy) bool {
	t.Helper()
	m := storageArgs.FindStringSubmatch(args)
	switch {
	case m == nil && args == "store.mount_path, store" && p.loop && slices.Equal(s.loops, []string{additionalStorageLoop}):
		return false
	case m == nil:
		t.Errorf("%s: add_storage(%s): want a literal container path and an allowed source", rel, args)
	case hostPathDict.MatchString(m[2]):
		if host := hostPathDict.FindStringSubmatch(m[2])[1]; p.hostPaths[m[1]] != host {
			t.Errorf("%s: add_storage(%s): host path %s on %s is not in the allow-list", rel, args, host, m[1])
			return false
		}
		return true
	case storageKeyArg.MatchString(m[2]):
		if key := storageKeyArg.FindStringSubmatch(m[2])[1]; p.keys[key] != m[1] {
			t.Errorf("%s: add_storage(%s): values.storage.%s on %s is not allowed", rel, args, key, m[1])
		}
	default:
		t.Errorf("%s: add_storage(%s): the source must be values.storage.<key> or a literal read-only host path", rel, args)
	}
	return false
}

// The storage policies of the two catalog apps.
var (
	hubStoragePolicy = storagePolicy{
		keys: map[string]string{"data": "/data"},
		loop: true,
	}
	agentStoragePolicy = storagePolicy{
		keys: map[string]string{"state": "/var/lib/ovp-agent"},
		hostPaths: map[string]string{
			"/host/proc":           "/proc",
			"/host/sys":            "/sys",
			"/host/etc/os-release": "/etc/os-release",
		},
	}
)

func args(cs []jinjaStmt) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.text)
	}
	return out
}

// envOf returns the literal environment the template sets (name → value
// expression), failing on duplicates.
func envOf(t *testing.T, rel string, c map[string][]jinjaStmt) map[string]string {
	t.Helper()
	env := map[string]string{}
	re := regexp.MustCompile(`^"([A-Z_]+)", (.+)$`)
	for _, a := range args(c["environment.add_env"]) {
		m := re.FindStringSubmatch(a)
		if m == nil {
			t.Errorf("%s: add_env(%s): want a literal name", rel, a)
			continue
		}
		if _, dup := env[m[1]]; dup {
			t.Errorf("%s: %s set twice", rel, m[1])
		}
		env[m[1]] = m[2]
	}
	return env
}

// checkValueRefs checks that every values.x.y the template reads exists in
// questions.yaml or ix_values.yaml.
func checkValueRefs(t *testing.T, app string, stmts []jinjaStmt) {
	t.Helper()
	paths := map[string]question{}
	questionPaths(loadQuestions(t, app).Questions, "", paths)
	known := map[string]bool{}
	for p := range paths {
		known[p] = true
	}
	valuePaths(loadYAML(t, truenasApps+app+"/ix_values.yaml"), "", known)
	ref := regexp.MustCompile(`\bvalues\.([a-z_][a-z_0-9.]*[a-z_0-9])`)
	for _, s := range stmts {
		for _, m := range ref.FindAllStringSubmatch(s.text, -1) {
			if !known[m[1]] {
				t.Errorf("%s: the template reads values.%s, which neither questions.yaml nor ix_values.yaml defines", app, m[1])
			}
		}
	}
}

// checkRisks checks that every risk the library detects is declared and
// returns the declared risks (library/2.3.23 notes.py).
func checkRisks(t *testing.T, rel string, c map[string][]jinjaStmt) []string {
	t.Helper()
	var declared []string
	for _, a := range args(c["notes.declare_risk"]) {
		declared = append(declared, strings.Trim(a, `"`))
	}
	need := map[string]bool{
		"host_network":  slices.Contains(args(c["set_network_mode"]), `"host"`),
		"host_pid":      slices.Contains(args(c["set_pid_mode"]), `"host"`),
		"docker_access": len(c["add_docker_socket"]) > 0,
	}
	for risk, detected := range need {
		if detected && !slices.Contains(declared, risk) {
			t.Errorf("%s: %s is detected by the library but not declared", rel, risk)
		}
	}
	return declared
}

func TestTrueNASCatalogHubTemplate(t *testing.T) {
	const app = "omniviewplus-hub"
	rel := truenasApps + app + "/templates/docker-compose.yaml"
	stmts := parseTemplate(t, rel)
	checkValueRefs(t, app, stmts)
	c := calls(t, rel, stmts, hubStoragePolicy)

	if got := args(c["set_user"]); !slices.Equal(got, []string{"values.run_as.user, values.run_as.group"}) {
		t.Errorf("hub: set_user(%v), want the run_as question", got)
	}
	q := map[string]question{}
	questionPaths(loadQuestions(t, app).Questions, "", q)
	for _, p := range []string{"run_as.user", "run_as.group"} {
		if d, _ := q[p].Schema.Default.(int); d < 568 {
			t.Errorf("hub: %s default %v; the hub never runs as root", p, q[p].Schema.Default)
		}
	}
	if len(c["set_network_mode"])+len(c["set_pid_mode"])+len(c["add_docker_socket"]) > 0 {
		t.Error("hub: no host network, PID namespace or Docker socket")
	}
	env := envOf(t, rel, c)
	for k, want := range map[string]string{
		"OVP_INSTALL_TYPE": `"docker"`,
		"OVP_DATA_DIR":     `"/data"`,
		"OVP_LISTEN":       `":%d"|format(values.network.web_port.port_number)`,
	} {
		if env[k] != want {
			t.Errorf("hub: %s = %s, want %s", k, env[k], want)
		}
	}
	if hc := args(c["healthcheck.set_test"]); len(hc) != 1 || !strings.Contains(hc[0], `"path": "/healthz"`) || !strings.HasPrefix(hc[0], `"wget"`) {
		t.Errorf("hub: health check %v, want wget on /healthz (the image has BusyBox wget, no curl)", hc)
	}
	storage := args(c["add_storage"])
	if !slices.Contains(storage, `"/data", values.storage.data`) || strings.Contains(strings.Join(storage, " "), "host_path_config") {
		t.Errorf("hub: storage %v, want /data from the storage question and no fixed host path", storage)
	}
	if got := args(c["portals.add"]); !slices.Equal(got, []string{"values.network.web_port"}) {
		t.Errorf("hub: portals %v", got)
	}
	// The "Host Network" question can switch the hub to the host network
	// (the library does that on its own), so the risk is declared.
	if !slices.Contains(checkRisks(t, rel, c), "host_network") {
		t.Error("hub: declare host_network (the Host Network question)")
	}
	if _, ok := q["network.host_network"]; !ok {
		t.Error("hub: the Host Network question is missing")
	}
}

func TestTrueNASCatalogAgentTemplate(t *testing.T) {
	const app = "omniviewplus-agent"
	rel := truenasApps + app + "/templates/docker-compose.yaml"
	stmts := parseTemplate(t, rel)
	checkValueRefs(t, app, stmts)
	c := calls(t, rel, stmts, agentStoragePolicy)

	// Decision P3-g: the image's user 10001, not root and not privileged
	// (calls() already rejects set_privileged, add_caps and the like).
	if got := args(c["set_user"]); !slices.Equal(got, []string{"10001, 10001"}) {
		t.Errorf("agent: set_user(%v), want 10001, 10001", got)
	}
	if got := args(c["set_network_mode"]); !slices.Equal(got, []string{`"host"`}) {
		t.Errorf("agent: network mode %v", got)
	}
	if got := args(c["set_pid_mode"]); !slices.Equal(got, []string{`"host"`}) {
		t.Errorf("agent: PID mode %v", got)
	}
	if len(c["healthcheck.disable"]) != 1 || len(c["add_port"])+len(c["portals.add"]) > 0 {
		t.Error("agent: no health check, ports or portals (it has no web page)")
	}

	// Host paths: read-only /proc, /sys and /etc/os-release only (calls()
	// enforces agentStoragePolicy). The catalog library refuses a mount of
	// the host's / (validations.py RESTRICTED_IN), so there is no HOST_ROOT
	// (preflight A1) and the disk collector is off (decision P3-y).
	mounts := map[string]string{}
	for _, a := range args(c["add_storage"]) {
		if m := storageArgs.FindStringSubmatch(a); m != nil && hostPathDict.MatchString(m[2]) {
			mounts[m[1]] = hostPathDict.FindStringSubmatch(m[2])[1]
		}
	}
	if !maps.Equal(mounts, agentStoragePolicy.hostPaths) {
		t.Errorf("agent: host mounts %v, want %v", mounts, agentStoragePolicy.hostPaths)
	}
	if got := args(c["add_storage"]); len(got) != len(agentStoragePolicy.hostPaths)+1 || !slices.Contains(got, `"/var/lib/ovp-agent", values.storage.state`) {
		t.Errorf("agent: storage %v, want the host paths and the state only", got)
	}
	meta := loadYAML(t, truenasApps+app+"/app.yaml")
	var declared []string
	for _, m := range meta["host_mounts"].([]any) {
		declared = append(declared, m.(map[string]any)["host_path"].(string))
	}
	if want := []string{"/proc", "/sys", "/etc/os-release", "/var/run/docker.sock"}; !slices.Equal(declared, want) {
		t.Errorf("agent/app.yaml: host_mounts %v, want %v", declared, want)
	}

	env := envOf(t, rel, c)
	for k, want := range map[string]string{
		"OVP_INSTALL_TYPE": `"docker"`,
		"OVP_HUB":          "values.omniviewplus_agent.hub",
		"HOST_PROC":        `"/host/proc"`,
		"HOST_SYS":         `"/host/sys"`,
		"HOST_ETC":         `"/host/etc"`,
		"OVP_COLLECTORS":   `"all,-disk"`, // no HOST_ROOT: no container numbers under host labels (P3-y)
	} {
		if env[k] != want {
			t.Errorf("agent: %s = %s, want %s", k, env[k], want)
		}
	}
	if _, ok := env["HOST_ROOT"]; ok {
		t.Error("agent: HOST_ROOT set, but the catalog cannot mount the host's /")
	}

	// The Docker socket is an opt-in (D1, D4, P3-g): only inside the
	// docker_enable condition, off by default, with the D4 warning.
	for _, s := range c["add_docker_socket"] {
		if !slices.Equal(s.conds, []string{"values.omniviewplus_agent.docker_enable"}) {
			t.Errorf("agent: add_docker_socket() outside {%% if values.omniviewplus_agent.docker_enable %%}: %v", s.conds)
		}
	}
	if len(c["add_docker_socket"]) != 1 {
		t.Errorf("agent: %d add_docker_socket() calls, want 1", len(c["add_docker_socket"]))
	}
	q := map[string]question{}
	questionPaths(loadQuestions(t, app).Questions, "", q)
	if d := q["omniviewplus_agent.docker_enable"]; d.Schema.Default != false || !strings.Contains(d.Desc, optInWarning) {
		t.Errorf("agent: docker_enable must default to false and carry the warning %q: %+v", optInWarning, d)
	}
	if !q["omniviewplus_agent.hub"].Schema.Required {
		t.Error("agent: the hub address is required")
	}
	// Tokens only when set, so an empty question does not override the
	// device token in the state volume with an empty variable.
	for _, k := range []string{"OVP_ENROLL_TOKEN", "OVP_TOKEN"} {
		for _, s := range stmts {
			if strings.Contains(s.text, `add_env("`+k+`"`) && len(s.conds) != 1 {
				t.Errorf("agent: %s must be added only when its question is set", k)
			}
		}
	}
	declared = checkRisks(t, rel, c)
	if !slices.Equal(slices.Sorted(slices.Values(declared)), []string{"docker_access", "host_network", "host_pid"}) {
		t.Errorf("agent: declared risks %v", declared)
	}
	readme := string(readRepoFile(t, truenasApps+app+"/README.md"))
	for _, want := range []string{"Install via YAML", "Disk usage (space used and free) is not reported", "OVP_COLLECTORS=all,-disk"} {
		if !strings.Contains(readme, want) {
			t.Errorf("agent/README.md must say %q (disk usage is off, Install via YAML has it)", want)
		}
	}
	// Additional Storage only served disk usage, which is off.
	if _, ok := q["storage.additional_storage"]; ok {
		t.Error("agent: the Additional Storage question is gone with the disk collector")
	}
}

// TestTrueNASTemplateCheckerRejects feeds the template checks bad templates,
// among them the bypasses of the Tasks 6-8 review (A-C), so that they cannot
// pass by accident.
func TestTrueNASTemplateCheckerRejects(t *testing.T) {
	const end = "{{ tpl.render() | tojson }}\n"
	for name, text := range map[string]string{
		"privileged": "{% do c1.set_privileged(true) %}\n" + end,
		"caps":       "{% do c1.add_caps([\"SYS_ADMIN\"]) %}\n" + end,
		"secopt":     "{% do c1.remove_security_opt(\"no-new-privileges\") %}\n" + end,
		"inset":      "{% set x = c1.set_privileged(true) %}\n" + end,
		"nested":     "{% do c1.environment.add_env(\"X\", c1.add_caps([\"NET_ADMIN\"])) %}\n" + end,
		"raw":        "{% do c1.set_user(10001, 10001) %}\nservices: {}\n" + end,
		"expr":       "{{ values.omniviewplus_agent.token }}\n" + end,
		"macro":      "{% macro x() %}{% endmacro %}\n" + end,
		"unclosed":   "{% if values.x %}\n" + end,
		"noend":      "{% do c1.set_user(10001, 10001) %}\n",
		// Review A: a host_path dict built in a set, mounted read-write.
		"A-set-host-path": "{% set root = {\"type\": \"host_path\", \"read_only\": false, \"host_path_config\": {\"path\": \"/mnt/tank\"}} %}\n" +
			"{% do c1.add_storage(\"/host/root\", root) %}\n" + end,
		// Review B: a subscript call.
		"B-subscript":    "{% set x = c1[\"set_privileged\"](true) %}\n" + end,
		"B-subscript-sq": "{% do c1['add_caps']([\"SYS_ADMIN\"]) %}\n" + end,
		"B-attr-filter":  "{% set x = (c1|attr(\"set_privileged\"))(true) %}\n" + end,
		"B-bare-alias":   "{% set f = c1.set_user %}\n{% do f(0, 0) %}\n" + end,
		// Review C: a space before the parenthesis or around the dot.
		"C-space-paren":   "{% do c1.environment.add_env(\"X\", c1.add_caps ([\"SYS_ADMIN\"])) %}\n" + end,
		"C-space-dot":     "{% do c1 . set_privileged (true) %}\n" + end,
		"C-parenthesised": "{% do (c1).set_privileged(true) %}\n" + end,
		// Host paths and storage outside the policy.
		"host-path-not-listed": "{% do c1.add_storage(\"/host/root\", {\"type\": \"host_path\", \"read_only\": true, \"host_path_config\": {\"path\": \"/\"}}) %}\n" + end,
		"host-path-rw":         "{% do c1.add_storage(\"/host/proc\", {\"type\": \"host_path\", \"read_only\": false, \"host_path_config\": {\"path\": \"/proc\"}}) %}\n" + end,
		"host-path-other-path": "{% do c1.add_storage(\"/host/proc\", {\"type\": \"host_path\", \"read_only\": true, \"host_path_config\": {\"path\": \"/mnt\"}}) %}\n" + end,
		"host-path-in-env":     "{% do c1.environment.add_env(\"X\", \"host_path\") %}\n" + end,
		"unknown-storage-key":  "{% do c1.add_storage(\"/x\", values.storage.extra) %}\n" + end,
		"storage-key-moved":    "{% do c1.add_storage(\"/host/root\", values.storage.state) %}\n" + end,
		"storage-alias":        "{% set s = values.storage.state %}\n{% do c1.add_storage(\"/var/lib/ovp-agent\", s) %}\n" + end,
		"loop-not-allowed":     "{% for store in values.storage.additional_storage %}\n{% do c1.add_storage(store.mount_path, store) %}\n{% endfor %}\n" + end,
		"store-outside-loop":   "{% do c1.add_storage(store.mount_path, store) %}\n" + end,
		"bare-function":        "{% set x = range(3) %}\n" + end,
		"devices":              "{% do c1.devices.add_device(\"/dev/sda\", \"/dev/sda\") %}\n" + end,
	} {
		errs := record(t, func(tb testing.TB) {
			calls(tb, name, parseTemplateText(tb, name, text), agentStoragePolicy)
		})
		if len(errs) == 0 {
			t.Errorf("%s: the template checks accepted it", name)
		}
	}
	// Good templates pass: the agent's kinds of statements, and the hub's
	// additional storage loop under the hub policy.
	good := "{% set c1 = tpl.add_container(values.consts.x, \"image\") %}\n{% if values.a %}\n  {% do c1.add_docker_socket() %}\n{% endif %}\n" +
		"{% do c1.add_storage(\"/host/proc\", {\"type\": \"host_path\", \"read_only\": true, \"host_path_config\": {\"path\": \"/proc\"}}) %}\n" +
		"{% do c1.add_storage(\"/var/lib/ovp-agent\", values.storage.state) %}\n" +
		"{% do c1.environment.add_env(\"OVP_LISTEN\", \":%d\"|format(values.p)) %}\n" + end
	if errs := record(t, func(tb testing.TB) { calls(tb, "good", parseTemplateText(tb, "good", good), agentStoragePolicy) }); len(errs) > 0 {
		t.Errorf("good template: %v", errs)
	}
	hub := "{% for store in values.storage.additional_storage %}\n{% do c1.add_storage(store.mount_path, store) %}\n{% endfor %}\n" + end
	if errs := record(t, func(tb testing.TB) { calls(tb, "hub", parseTemplateText(tb, "hub", hub), hubStoragePolicy) }); len(errs) > 0 {
		t.Errorf("hub loop: %v", errs)
	}
}
