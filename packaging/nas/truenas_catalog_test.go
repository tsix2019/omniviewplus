package nas

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Static checks of the TrueNAS catalog templates (Jinja for the truenas/apps
// library). Rendering needs the catalog's ci.py, which runs in CI only
// (decision P3-j), so these checks parse the templates instead. They are an
// allow-list, not a deny-list:
//
//   - Every statement must match an exact shape. set: only the per-app
//     targets (tpl, c1, perm_container, perms_config), each once, top level,
//     with an exact right-hand side. if: a values.* truth test or
//     perm_container.has_actions(). for: only the hub's additional storage
//     loop. The only expression is the final {{ tpl.render() | tojson }}.
//   - Every call site in every statement and expression is recorded. A
//     library call (anything that changes the container) may only be the
//     single top-level call of a do statement, from the app's list of full
//     call chains (c1.set_user, tpl.notes.declare_risk, ...), and its
//     arguments must match that method's shape. Elsewhere only the exact
//     non-library calls of nonLibraryCalls and the format filter are allowed.
//   - No subscripts at all (c1["set_privileged"], c1[k], x()[0], "s"[0]):
//     Jinja's item lookup falls back to attributes, so a subscript reaches any
//     method. The templates need none; list and dict literals stay allowed.
//   - Defence in depth: identifiers naming a privilege setter or a way around
//     the checks fail anywhere, and "host_path" appears only in an allowed
//     literal, read-only add_storage.

// scannedTag is one Jinja tag: kind '%' (statement), '{' (expression) or
// '#' (comment), and its body without the delimiters and whitespace control.
type scannedTag struct {
	kind byte
	body string
}

// scanTags splits a template into tags the way Jinja's lexer does, so that
// the checks see the statements Jinja runs: a tag starts at the earliest
// "{%", "{{" or "{#"; a comment ends at the first "#}"; a statement or
// expression ends at the first "%}" or "}}" that is outside a string (single
// or double quoted, with backslash escapes) and outside open brackets (Jinja
// ignores block and variable ends while its balancing stack is not empty).
// rest is the text outside tags.
func scanTags(text string) (tags []scannedTag, rest string, err error) {
	var out strings.Builder
	i := 0
	for i < len(text) {
		k := i
		for k+1 < len(text) && !(text[k] == '{' && strings.IndexByte("%{#", text[k+1]) >= 0) {
			k++
		}
		if k+1 >= len(text) {
			out.WriteString(text[i:])
			break
		}
		out.WriteString(text[i:k])
		kind := text[k+1]
		start := k + 2
		if kind == '#' {
			end := strings.Index(text[start:], "#}")
			if end < 0 {
				return nil, "", fmt.Errorf("unterminated comment at byte %d", k)
			}
			tags = append(tags, scannedTag{'#', text[start : start+end]})
			i = start + end + 2
			continue
		}
		closer := "%}"
		if kind == '{' {
			closer = "}}"
		}
		var stack []byte
		var quote byte
		p, end := start, -1
		for p < len(text) && end < 0 {
			c := text[p]
			switch {
			case quote != 0:
				if c == '\\' {
					p++
				} else if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case len(stack) == 0 && strings.HasPrefix(text[p:], closer):
				end = p
				continue
			case c == '(' || c == '[' || c == '{':
				stack = append(stack, map[byte]byte{'(': ')', '[': ']', '{': '}'}[c])
			case c == ')' || c == ']' || c == '}':
				if len(stack) == 0 || stack[len(stack)-1] != c {
					return nil, "", fmt.Errorf("unbalanced %q at byte %d", c, p)
				}
				stack = stack[:len(stack)-1]
			}
			p++
		}
		if end < 0 {
			return nil, "", fmt.Errorf("unterminated tag at byte %d", k)
		}
		body := strings.TrimSpace(strings.TrimRight(strings.TrimLeft(text[start:end], "-+"), "-+"))
		tags = append(tags, scannedTag{kind, body})
		i = end + 2
	}
	return tags, out.String(), nil
}

type jinjaStmt struct {
	text  string
	conds []string // enclosing if conditions
	loops []string // enclosing for statements
}

// parseTemplateText returns the statements of a template, each with the if
// conditions and for loops it sits in, and checks the template's frame: no
// backslash anywhere (no allowed shape needs one, and escapes are where a
// scanner and Jinja could disagree), only set, do, if/endif and for/endfor
// statements, no text outside tags, and exactly one expression, the final
// {{ tpl.render() | tojson }}.
func parseTemplateText(t testing.TB, rel, text string) []jinjaStmt {
	t.Helper()
	if strings.Contains(text, `\`) {
		t.Errorf("%s: contains a backslash; the catalog templates may not use escapes", rel)
	}
	tags, rest, err := scanTags(text)
	if err != nil {
		t.Errorf("%s: %v", rel, err)
		return nil
	}
	var stmts []jinjaStmt
	var conds, loops []string
	exprs := 0
	for _, tag := range tags {
		switch tag.kind {
		case '{':
			exprs++
			if tag.body != "tpl.render() | tojson" {
				t.Errorf("%s: expression {{ %s }}; only {{ tpl.render() | tojson }} is allowed", rel, tag.body)
			}
		case '%':
			s := tag.body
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
	}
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

// jtok is one token of a Jinja statement: an identifier ('i'), a string
// ('s'), a number ('n') or punctuation ('p').
type jtok struct {
	k byte
	s string
}

var jtokRE = regexp.MustCompile(`(?s)\s*(?:([A-Za-z_]\w*)|("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')|([0-9][0-9.]*)|(\S))`)

// jinjaKeywords may precede a list literal; after any other identifier a
// "[" is a subscript.
var jinjaKeywords = map[string]bool{"in": true, "and": true, "or": true, "not": true, "if": true, "else": true, "is": true, "do": true}

func tokenize(text string) []jtok {
	var out []jtok
	for _, m := range jtokRE.FindAllStringSubmatch(text, -1) {
		switch {
		case m[1] != "":
			out = append(out, jtok{'i', m[1]})
		case m[2] != "":
			out = append(out, jtok{'s', m[2]})
		case m[3] != "":
			out = append(out, jtok{'n', m[3]})
		case m[4] != "":
			out = append(out, jtok{'p', m[4]})
		}
	}
	return out
}

func (t jtok) is(p string) bool { return t.k == 'p' && t.s == p }

// callSite is one call in a statement: the dotted name before "(" and
// whether it is a filter ("x|format(...)").
type callSite struct {
	chain  string
	filter bool
}

// callSites returns every call of a statement and reports every subscript
// and every call whose callee is not a plain dotted name (a call result,
// a subscript, a parenthesised expression or a string).
func callSites(t testing.TB, rel, text string) []callSite {
	t.Helper()
	toks := tokenize(text)
	var sites []callSite
	for i, tk := range toks {
		if i == 0 {
			continue
		}
		prev := toks[i-1]
		if tk.is("[") && ((prev.k == 'i' && !jinjaKeywords[prev.s]) || prev.k == 's' || prev.is(")") || prev.is("]")) {
			t.Errorf("%s: {%% %s %%}: subscripts are not allowed in the catalog templates", rel, text)
		}
		if !tk.is("(") {
			continue
		}
		switch {
		case prev.k == 'i':
			chain, j := prev.s, i-2
			for j >= 1 && toks[j].is(".") && toks[j-1].k == 'i' {
				chain, j = toks[j-1].s+"."+chain, j-2
			}
			if j >= 0 && toks[j].is(".") {
				t.Errorf("%s: {%% %s %%}: %s() is called on an expression", rel, text, chain)
			}
			sites = append(sites, callSite{chain, j >= 0 && toks[j].is("|")})
		case prev.is(")") || prev.is("]") || prev.k == 's':
			t.Errorf("%s: {%% %s %%}: a call on an expression is not allowed", rel, text)
		}
	}
	return sites
}

// nonLibraryCalls are the only calls allowed outside a do statement, each
// as an exact call chain (the format filter is allowed everywhere).
var nonLibraryCalls = []string{"ix_lib.base.render.Render", "tpl.add_container", "tpl.deps.perms", "perm_container.has_actions"}

// identToken and forbiddenToken: defence in depth on top of the allow-list.
var (
	identToken     = regexp.MustCompile(`[A-Za-z_]\w*`)
	forbiddenToken = regexp.MustCompile(`(?i)privileged|^caps?$|_caps?$|cap_add|cap_drop|security|device|ipc|sysctl|cgroup|add_group|userns|command|entrypoint|^attr$|getattr|__|^join$|^map$|^select$|^macro$|^call$|^include$|^import$|^extends$|^block$`)
)

// templatePolicy is everything one catalog template may do.
type templatePolicy struct {
	// methods are the library calls the app's do statements may make, as
	// full call chains.
	methods []string
	// sets maps every allowed set target to the exact right-hand side.
	sets map[string]*regexp.Regexp
	// keys maps values.storage.<key> to the container path it is mounted on.
	keys map[string]string
	// hostPaths maps a container path to the host path mounted read-only on
	// it, as a literal host_path dict. No other host path may appear.
	hostPaths map[string]string
	// loop allows the hub's additional storage loop, in which store is
	// mounted on store.mount_path.
	loop bool
}

const additionalStorageLoop = "for store in values.storage.additional_storage"

// argShapes are the argument shapes of the library calls. set_user,
// healthcheck.set_test and add_env values are checked further per app.
var argShapes = map[string]*regexp.Regexp{
	"c1.set_user":                       regexp.MustCompile(`^(values\.run_as\.user, values\.run_as\.group|[0-9]+, [0-9]+)$`),
	"c1.set_network_mode":               regexp.MustCompile(`^"host"$`),
	"c1.set_pid_mode":                   regexp.MustCompile(`^"host"$`),
	"c1.healthcheck.disable":            regexp.MustCompile(`^$`),
	"c1.healthcheck.set_test":           regexp.MustCompile(`^"wget", \{"port": values\.network\.web_port\.port_number, "path": "/healthz"(, "spider": false)?(, "busybox": true)?\}$`),
	"c1.environment.add_env":            regexp.MustCompile(`^"[A-Z_]+", ("[^"\\]*"|values(\.[a-z_]+)+|":%d"\|format\(values(\.[a-z_]+)+\))$`),
	"c1.environment.add_user_envs":      regexp.MustCompile(`^values\.omniviewplus_(hub|agent)\.additional_envs$`),
	"c1.add_port":                       regexp.MustCompile(`^values\.network\.web_port$`),
	"c1.add_storage":                    regexp.MustCompile(`.`), // checkStorageCall
	"c1.add_docker_socket":              regexp.MustCompile(`^$`),
	"perm_container.add_or_skip_action": regexp.MustCompile(`^("[a-z_]+", values\.storage\.[a-z_]+|store\.mount_path, store), perms_config$`),
	"perm_container.activate":           regexp.MustCompile(`^$`),
	"c1.depends.add_dependency":         regexp.MustCompile(`^values\.consts\.perms_container_name, "service_completed_successfully"$`),
	"tpl.portals.add":                   regexp.MustCompile(`^values\.network\.web_port$`),
	"tpl.notes.declare_risk":            regexp.MustCompile(`^"(host_network|host_pid|docker_access)"$`),
}

var (
	doStmt        = regexp.MustCompile(`^do ([a-z_][a-z_0-9]*(?:\.[a-z_][a-z_0-9]*)+)\((.*)\)$`)
	setStmt       = regexp.MustCompile(`^set ([A-Za-z_]\w*) = (.+)$`)
	ifValues      = regexp.MustCompile(`^values(\.[a-z_]+)+$`)
	storageArgs   = regexp.MustCompile(`^"([^"\\]+)", (.+)$`)
	hostPathDict  = regexp.MustCompile(`^\{"type": "host_path", "read_only": true, "host_path_config": \{"path": "([^"\\]+)"\}\}$`)
	storageKeyArg = regexp.MustCompile(`^values\.storage\.([a-z_]+)$`)
	skipAction    = regexp.MustCompile(`^"[a-z_]+", values\.storage\.([a-z_]+), perms_config$`)
)

// balanced reports whether the parentheses of s never close more than they
// opened and end balanced, so that "do x(a)(b)" or "do x(a), y(b)" cannot
// pass as one call.
func balanced(s string) bool {
	depth := 0
	for _, tk := range tokenize(s) {
		switch {
		case tk.is("("):
			depth++
		case tk.is(")"):
			if depth--; depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

// checkTemplate parses a template and checks it against p. It returns the
// library calls keyed by method (the chain without its receiver variable:
// "set_user", "healthcheck.set_test", "notes.declare_risk", ...), each with
// its argument text, conditions and loops.
func checkTemplate(t testing.TB, rel, text string, p templatePolicy) ([]jinjaStmt, map[string][]jinjaStmt) {
	t.Helper()
	stmts := parseTemplateText(t, rel, text)
	out := map[string][]jinjaStmt{}
	setSeen := map[string]bool{}
	for _, s := range stmts {
		sites := callSites(t, rel, s.text)
		for _, tok := range identToken.FindAllString(s.text, -1) {
			if forbiddenToken.MatchString(tok) {
				t.Errorf("%s: {%% %s %%}: %q is not allowed in the catalog templates", rel, s.text, tok)
			}
		}
		for _, l := range s.loops {
			if !p.loop || l != additionalStorageLoop || len(s.loops) > 1 {
				t.Errorf("%s: {%% %s %%} is not allowed", rel, l)
			}
		}
		word, _, _ := strings.Cut(s.text, " ")
		allowedHostPath := false
		switch word {
		case "set":
			m := setStmt.FindStringSubmatch(s.text)
			switch {
			case m == nil:
				t.Errorf("%s: {%% %s %%}: want set NAME = VALUE", rel, s.text)
			case p.sets[m[1]] == nil:
				t.Errorf("%s: {%% %s %%}: %s is not an allowed set target", rel, s.text, m[1])
			case !p.sets[m[1]].MatchString(m[2]):
				t.Errorf("%s: {%% %s %%}: %s may only be set to %s", rel, s.text, m[1], p.sets[m[1]])
			case setSeen[m[1]] || len(s.conds)+len(s.loops) > 0:
				t.Errorf("%s: {%% %s %%}: %s is set twice or not at the top level", rel, s.text, m[1])
			}
			if m != nil {
				setSeen[m[1]] = true
			}
			checkNonLibrary(t, rel, s.text, sites)
		case "if":
			if c := strings.TrimPrefix(s.text, "if "); !ifValues.MatchString(c) && c != "perm_container.has_actions()" {
				t.Errorf("%s: {%% %s %%}: an if may only test values.* or perm_container.has_actions()", rel, s.text)
			}
			if len(s.loops) > 0 {
				t.Errorf("%s: {%% %s %%}: no if inside a loop", rel, s.text)
			}
			checkNonLibrary(t, rel, s.text, sites)
		case "for":
			if !p.loop || s.text != additionalStorageLoop || len(s.conds) > 0 {
				t.Errorf("%s: {%% %s %%} is not allowed", rel, s.text)
			}
			checkNonLibrary(t, rel, s.text, sites)
		case "endif", "endfor":
			if s.text != word {
				t.Errorf("%s: {%% %s %%}", rel, s.text)
			}
		case "do":
			m := doStmt.FindStringSubmatch(s.text)
			if m == nil || !balanced(m[2]) || len(sites) == 0 || sites[0].chain != m[1] {
				t.Errorf("%s: {%% %s %%}: a do statement is exactly one library call", rel, s.text)
				break
			}
			chain, a := m[1], m[2]
			if !slices.Contains(p.methods, chain) {
				t.Errorf("%s: {%% %s %%}: %s() is not allowed in this template", rel, s.text, chain)
			} else if !argShapes[chain].MatchString(a) {
				t.Errorf("%s: {%% %s %%}: the arguments of %s() must match %s", rel, s.text, chain, argShapes[chain])
			}
			// Inside the call only the format filter may be called.
			for _, c := range sites[1:] {
				if c.chain != "format" || !c.filter {
					t.Errorf("%s: {%% %s %%}: %s() is not allowed in an argument", rel, s.text, c.chain)
				}
			}
			if len(s.loops) > 0 && a != "store.mount_path, store" && a != "store.mount_path, store, perms_config" {
				t.Errorf("%s: {%% %s %%}: the loop may only mount store", rel, s.text)
			}
			switch chain {
			case "c1.add_storage":
				allowedHostPath = checkStorageCall(t, rel, a, s, p)
			case "perm_container.add_or_skip_action":
				if sm := skipAction.FindStringSubmatch(a); sm != nil && p.keys[sm[1]] == "" {
					t.Errorf("%s: {%% %s %%}: values.storage.%s is not allowed", rel, s.text, sm[1])
				} else if sm == nil && len(s.loops) == 0 {
					t.Errorf("%s: {%% %s %%}: store outside the loop", rel, s.text)
				}
			}
			_, key, _ := strings.Cut(chain, ".")
			if strings.HasPrefix(chain, "perm_container.") {
				key = strings.TrimPrefix(chain, "perm_container.")
			}
			out[key] = append(out[key], jinjaStmt{a, s.conds, s.loops})
		}
		if strings.Contains(s.text, "host_path") && !allowedHostPath {
			t.Errorf("%s: {%% %s %%}: host paths are allowed only as literal, read-only add_storage arguments", rel, s.text)
		}
	}
	return stmts, out
}

// checkNonLibrary checks that a statement other than do calls only
// nonLibraryCalls and the format filter.
func checkNonLibrary(t testing.TB, rel, text string, sites []callSite) {
	t.Helper()
	for _, c := range sites {
		if !slices.Contains(nonLibraryCalls, c.chain) && !(c.filter && c.chain == "format") {
			t.Errorf("%s: {%% %s %%}: %s() is only allowed as a do statement, if at all", rel, text, c.chain)
		}
	}
}

// checkStorageCall checks the arguments of one add_storage call against p
// and reports whether it is an allowed literal host path.
func checkStorageCall(t testing.TB, rel, args string, s jinjaStmt, p templatePolicy) bool {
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

// setShapes returns the exact set statements of an app whose main
// container's name is consts.<container> and whose permissions run as uid,
// gid (Jinja expressions).
func setShapes(container, uid, gid string) map[string]*regexp.Regexp {
	q := regexp.QuoteMeta
	return map[string]*regexp.Regexp{
		"tpl":            regexp.MustCompile(`^ix_lib\.base\.render\.Render\(values\)$`),
		"c1":             regexp.MustCompile(`^tpl\.add_container\(values\.consts\.` + q(container) + `, "image"\)$`),
		"perm_container": regexp.MustCompile(`^tpl\.deps\.perms\(values\.consts\.perms_container_name\)$`),
		"perms_config":   regexp.MustCompile(`^\{"uid": ` + q(uid) + `, "gid": ` + q(gid) + `, "mode": "check"\}$`),
	}
}

// The policies of the two catalog apps.
var (
	hubPolicy = templatePolicy{
		methods: []string{
			"c1.set_user", "c1.healthcheck.set_test",
			"c1.environment.add_env", "c1.environment.add_user_envs",
			"c1.add_port", "c1.add_storage",
			"perm_container.add_or_skip_action", "perm_container.activate",
			"c1.depends.add_dependency", "tpl.portals.add", "tpl.notes.declare_risk",
		},
		sets: setShapes("hub_container_name", "values.run_as.user", "values.run_as.group"),
		keys: map[string]string{"data": "/data"},
		loop: true,
	}
	agentPolicy = templatePolicy{
		methods: []string{
			"c1.set_user", "c1.set_network_mode", "c1.set_pid_mode", "c1.healthcheck.disable",
			"c1.environment.add_env", "c1.environment.add_user_envs",
			"c1.add_storage", "c1.add_docker_socket",
			"perm_container.add_or_skip_action", "perm_container.activate",
			"c1.depends.add_dependency", "tpl.notes.declare_risk",
		},
		sets: setShapes("agent_container_name", "10001", "10001"),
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
func envOf(t testing.TB, rel string, c map[string][]jinjaStmt) map[string]string {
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

// checkRisks checks that every risk the library detects is declared and
// returns the declared risks (library/2.3.23 notes.py).
func checkRisks(t testing.TB, rel string, c map[string][]jinjaStmt) []string {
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

// catalogApp holds the files of one catalog app that the template checks
// compare with, loaded once with the real test.
type catalogApp struct {
	name, rel, text string
	known           map[string]bool // values.* paths of questions.yaml and ix_values.yaml
	q               map[string]question
	meta            map[string]any
	readme          string
}

func loadCatalogApp(t *testing.T, name string) catalogApp {
	t.Helper()
	a := catalogApp{name: name, rel: truenasApps + name + "/templates/docker-compose.yaml", q: map[string]question{}, known: map[string]bool{}}
	a.text = string(readRepoFile(t, a.rel))
	questionPaths(loadQuestions(t, name).Questions, "", a.q)
	for p := range a.q {
		a.known[p] = true
	}
	valuePaths(loadYAML(t, truenasApps+name+"/ix_values.yaml"), "", a.known)
	a.meta = loadYAML(t, truenasApps+name+"/app.yaml")
	a.readme = string(readRepoFile(t, truenasApps+name+"/README.md"))
	return a
}

// checkValueRefs checks that every values.x.y the template reads exists in
// questions.yaml or ix_values.yaml.
func checkValueRefs(t testing.TB, a catalogApp, stmts []jinjaStmt) {
	t.Helper()
	ref := regexp.MustCompile(`\bvalues\.([a-z_][a-z_0-9.]*[a-z_0-9])`)
	for _, s := range stmts {
		for _, m := range ref.FindAllStringSubmatch(s.text, -1) {
			if !a.known[m[1]] {
				t.Errorf("%s: the template reads values.%s, which neither questions.yaml nor ix_values.yaml defines", a.name, m[1])
			}
		}
	}
}

func checkHubTemplate(t testing.TB, a catalogApp, text string) {
	t.Helper()
	stmts, c := checkTemplate(t, a.rel, text, hubPolicy)
	checkValueRefs(t, a, stmts)

	if got := args(c["set_user"]); !slices.Equal(got, []string{"values.run_as.user, values.run_as.group"}) {
		t.Errorf("hub: set_user(%v), want the run_as question", got)
	}
	for _, p := range []string{"run_as.user", "run_as.group"} {
		if d, _ := a.q[p].Schema.Default.(int); d < 568 {
			t.Errorf("hub: %s default %v; the hub never runs as root", p, a.q[p].Schema.Default)
		}
	}
	env := envOf(t, a.rel, c)
	for k, want := range map[string]string{
		"OVP_INSTALL_TYPE": `"docker"`,
		"OVP_DATA_DIR":     `"/data"`,
		"OVP_LISTEN":       `":%d"|format(values.network.web_port.port_number)`,
	} {
		if env[k] != want {
			t.Errorf("hub: %s = %s, want %s", k, env[k], want)
		}
	}
	if hc := args(c["healthcheck.set_test"]); len(hc) != 1 {
		t.Errorf("hub: health check %v, want one wget on /healthz (the image has BusyBox wget, no curl)", hc)
	}
	if got := args(c["add_storage"]); !slices.Equal(got, []string{`"/data", values.storage.data`, "store.mount_path, store"}) {
		t.Errorf("hub: storage %v, want /data and the additional storage loop", got)
	}
	if got := args(c["portals.add"]); !slices.Equal(got, []string{"values.network.web_port"}) {
		t.Errorf("hub: portals %v", got)
	}
	// The "Host Network" question can switch the hub to the host network
	// (the library does that on its own), so the risk is declared.
	if !slices.Equal(checkRisks(t, a.rel, c), []string{"host_network"}) {
		t.Error("hub: declare host_network (the Host Network question) and nothing else")
	}
	if _, ok := a.q["network.host_network"]; !ok {
		t.Error("hub: the Host Network question is missing")
	}
}

func checkAgentTemplate(t testing.TB, a catalogApp, text string) {
	t.Helper()
	stmts, c := checkTemplate(t, a.rel, text, agentPolicy)
	checkValueRefs(t, a, stmts)

	// Decision P3-g: the image's user 10001, not root and not privileged.
	if got := args(c["set_user"]); !slices.Equal(got, []string{"10001, 10001"}) {
		t.Errorf("agent: set_user(%v), want 10001, 10001", got)
	}
	if len(c["set_network_mode"]) != 1 || len(c["set_pid_mode"]) != 1 || len(c["healthcheck.disable"]) != 1 {
		t.Error("agent: host network, host PID namespace and no health check, once each")
	}

	// Host paths: read-only /proc, /sys and /etc/os-release only. The
	// catalog library refuses a mount of the host's / (validations.py
	// RESTRICTED_IN), so there is no HOST_ROOT (preflight A1) and the disk
	// collector is off (decision P3-y).
	mounts := map[string]string{}
	for _, s := range args(c["add_storage"]) {
		if m := storageArgs.FindStringSubmatch(s); m != nil && hostPathDict.MatchString(m[2]) {
			mounts[m[1]] = hostPathDict.FindStringSubmatch(m[2])[1]
		}
	}
	if !maps.Equal(mounts, agentPolicy.hostPaths) {
		t.Errorf("agent: host mounts %v, want %v", mounts, agentPolicy.hostPaths)
	}
	if got := args(c["add_storage"]); len(got) != len(agentPolicy.hostPaths)+1 || !slices.Contains(got, `"/var/lib/ovp-agent", values.storage.state`) {
		t.Errorf("agent: storage %v, want the host paths and the state only", got)
	}
	var declared []string
	hm, _ := a.meta["host_mounts"].([]any)
	for _, m := range hm {
		mm, _ := m.(map[string]any)
		p, _ := mm["host_path"].(string)
		declared = append(declared, p)
	}
	if want := []string{"/proc", "/sys", "/etc/os-release", "/var/run/docker.sock"}; !slices.Equal(declared, want) {
		t.Errorf("agent/app.yaml: host_mounts %v, want %v", declared, want)
	}

	env := envOf(t, a.rel, c)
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

	// The Docker socket is an opt-in (D1, D4, P3-g): once, only inside the
	// docker_enable condition, off by default, with the D4 warning.
	if s := c["add_docker_socket"]; len(s) != 1 || !slices.Equal(s[0].conds, []string{"values.omniviewplus_agent.docker_enable"}) {
		t.Errorf("agent: add_docker_socket() must be called once, inside {%% if values.omniviewplus_agent.docker_enable %%}: %v", s)
	}
	if d := a.q["omniviewplus_agent.docker_enable"]; d.Schema.Default != false || !strings.Contains(d.Desc, optInWarning) {
		t.Errorf("agent: docker_enable must default to false and carry the warning %q: %+v", optInWarning, d)
	}
	if !a.q["omniviewplus_agent.hub"].Schema.Required {
		t.Error("agent: the hub address is required")
	}
	// Tokens only when set, so an empty question does not override the
	// device token in the state volume with an empty variable.
	for _, s := range c["environment.add_env"] {
		for _, k := range []string{"OVP_ENROLL_TOKEN", "OVP_TOKEN"} {
			if strings.HasPrefix(s.text, `"`+k+`"`) && len(s.conds) != 1 {
				t.Errorf("agent: %s must be added only when its question is set", k)
			}
		}
	}
	if risks := checkRisks(t, a.rel, c); !slices.Equal(slices.Sorted(slices.Values(risks)), []string{"docker_access", "host_network", "host_pid"}) {
		t.Errorf("agent: declared risks %v", risks)
	}
	for _, want := range []string{"Install via YAML", "Disk usage (space used and free) is not reported", "OVP_COLLECTORS=all,-disk"} {
		if !strings.Contains(a.readme, want) {
			t.Errorf("agent/README.md must say %q (disk usage is off, Install via YAML has it)", want)
		}
	}
	// Additional Storage only served disk usage, which is off.
	if _, ok := a.q["storage.additional_storage"]; ok {
		t.Error("agent: the Additional Storage question is gone with the disk collector")
	}
}

func TestTrueNASCatalogHubTemplate(t *testing.T) {
	a := loadCatalogApp(t, "omniviewplus-hub")
	checkHubTemplate(t, a, a.text)
}

func TestTrueNASCatalogAgentTemplate(t *testing.T) {
	a := loadCatalogApp(t, "omniviewplus-agent")
	checkAgentTemplate(t, a, a.text)
}

// TestTrueNASTemplateCheckerRejects feeds the statement checks bad template
// snippets, among them the bypasses of the Tasks 6-8 review (A-C), so that
// they cannot pass by accident.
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
		// Review B: subscript calls.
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
		errs := record(t, func(tb testing.TB) { checkTemplate(tb, name, text, agentPolicy) })
		if len(errs) == 0 {
			t.Errorf("%s: the template checks accepted it", name)
		}
	}
	// Good snippets pass: the agent's kinds of statements, and the hub's
	// additional storage loop under the hub policy.
	good := "{% set c1 = tpl.add_container(values.consts.agent_container_name, \"image\") %}\n{% if values.a %}\n  {% do c1.add_docker_socket() %}\n{% endif %}\n" +
		"{% do c1.add_storage(\"/host/proc\", {\"type\": \"host_path\", \"read_only\": true, \"host_path_config\": {\"path\": \"/proc\"}}) %}\n" +
		"{% do c1.add_storage(\"/var/lib/ovp-agent\", values.storage.state) %}\n" +
		"{% do c1.environment.add_env(\"OVP_X\", \":%d\"|format(values.p)) %}\n" + end
	if errs := record(t, func(tb testing.TB) { checkTemplate(tb, "good", good, agentPolicy) }); len(errs) > 0 {
		t.Errorf("good template: %v", errs)
	}
	hub := "{% for store in values.storage.additional_storage %}\n{% do c1.add_storage(store.mount_path, store) %}\n{% endfor %}\n" + end
	if errs := record(t, func(tb testing.TB) { checkTemplate(tb, "hub", hub, hubPolicy) }); len(errs) > 0 {
		t.Errorf("hub loop: %v", errs)
	}
}

// TestTrueNASTemplateProbes inserts each bypass attempt of the Tasks 6-8
// re-review (18 probes, 7 of which passed the round-1 checks) into the real
// agent or hub template and runs that app's complete template checks, which
// must fail.
func TestTrueNASTemplateProbes(t *testing.T) {
	agent := loadCatalogApp(t, "omniviewplus-agent")
	hub := loadCatalogApp(t, "omniviewplus-hub")
	const anchor = `{% do tpl.notes.declare_risk("host_network") %}`
	const loopBody = "{% do c1.add_storage(store.mount_path, store) %}"
	for _, p := range []struct {
		name, app, stmt string
		inLoop          bool
	}{
		// Passed in round 1.
		{"E1 set calls set_user", "agent", `{% set _ = c1.set_user(0, 0) %}`, false},
		{"E2 set mounts the socket", "agent", `{% set _ = c1.add_docker_socket() %}`, false},
		{"E3 if mounts the socket", "agent", `{% if c1.add_docker_socket() %}{% endif %}`, false},
		{"E4 set mounts storage", "agent", `{% set _ = c1.add_storage("/host/x", values.storage.state) %}`, false},
		{"F built key subscript", "agent", `{% set k = "set_privi" ~ "leged" %}{% set _ = c1[k](true) %}`, false},
		{"HL1 set in the hub loop", "hub", `{% set _ = c1.set_user(0, 0) %}`, true},
		{"HL2 store shadowed in the hub loop", "hub", `{% set store = values.storage.data %}`, true},
		// Caught in round 1 already.
		{"G key built with join", "agent", `{% set k = ["set_", "privileged"]|join %}{% set _ = c1[k](true) %}`, false},
		{"G2 do with a built key", "agent", `{% set k = "set_privi" ~ "leged" %}{% do c1[k](true) %}`, false},
		{"M macro", "agent", `{% macro m() %}{% do c1.set_user(0, 0) %}{% endmacro %}`, false},
		{"I include", "agent", `{% include "evil.yaml" %}`, false},
		{"I2 import", "agent", `{% import "evil.yaml" as evil %}`, false},
		{"W whitespace control -", "agent", `{%- do c1.set_user(0, 0) -%}`, false},
		{"W2 whitespace control +", "agent", `{%+ do c1.set_user(0, 0) %}`, false},
		{"L dict loop over setters", "agent", `{% for k, f in {"a": c1.set_user}.items() %}{% do f(0, 0) %}{% endfor %}`, false},
		{"L2 list loop over setters", "agent", `{% for f in [c1.set_user] %}{% do f(0, 0) %}{% endfor %}`, false},
		{"P attr with a concatenated name", "agent", `{% set _ = (c1|attr("set_" ~ "privileged"))(true) %}`, false},
		{"H2 second container with storage", "agent", `{% set c2 = tpl.add_container(values.consts.agent_container_name, "image") %}{% do c2.add_storage("/host/x", values.storage.state) %}`, false},
		// Re-review 2: an escaped quote that a regex tag scan takes as the end
		// of a string, hiding the next statement in what it thinks is a
		// comment. Jinja runs the hidden statement.
		{"X1 escaped quote hides set_privileged", "agent", `{% do c1.environment.add_env("X", "a\") %}{#") %}{% do c1.set_privileged(true) %}{# #}`, false},
		{"X2 escaped quote hides root and the socket", "agent", `{% do c1.environment.add_env("X", "a\") %}{#") %}{% do c1.set_user(0, 0) %}{% do c1.add_docker_socket() %}{# #}`, false},
		{"X3 escaped quote in the hub", "hub", `{% do c1.environment.add_env("X", "a\") %}{#") %}{% do c1.set_user(0, 0) %}{# #}`, false},
		{"X1q escaped single quote", "agent", `{% do c1.environment.add_env("X", 'a\') %}{#') %}{% do c1.set_privileged(true) %}{# #}`, false},
	} {
		a, check := agent, checkAgentTemplate
		if p.app == "hub" {
			a, check = hub, checkHubTemplate
		}
		anchorText, insert := anchor, p.stmt+"\n"+anchor
		if p.inLoop {
			anchorText, insert = loopBody, loopBody+"\n  "+p.stmt
		}
		if !strings.Contains(a.text, anchorText) {
			t.Fatalf("%s: the %s template has no %q to insert the probe at", p.name, p.app, anchorText)
		}
		text := strings.Replace(a.text, anchorText, insert, 1)
		errs := record(t, func(tb testing.TB) { check(tb, a, text) })
		if len(errs) == 0 {
			t.Errorf("probe %s: the %s template checks accepted it", p.name, p.app)
		} else {
			t.Logf("probe %s: %s", p.name, errs[0])
		}
		// The X probes must also fail without the backslash rule: the
		// string-aware scan exposes the hidden statement to the allow-list.
		if strings.HasPrefix(p.name, "X") && !slices.ContainsFunc(errs, func(e string) bool {
			return !strings.Contains(e, "backslash") && (strings.Contains(e, "set_privileged") || strings.Contains(e, "set_user"))
		}) {
			t.Errorf("probe %s: only the backslash rule caught it: %v", p.name, errs)
		}
	}
	// The unmodified templates pass.
	for _, a := range []catalogApp{agent, hub} {
		check := checkAgentTemplate
		if a.name == "omniviewplus-hub" {
			check = checkHubTemplate
		}
		if errs := record(t, func(tb testing.TB) { check(tb, a, a.text) }); len(errs) > 0 {
			t.Errorf("%s: %v", a.name, errs)
		}
	}
}

// TestJinjaScanTags pins how scanTags splits templates, to match Jinja's
// lexer (strings with backslash escapes and bracket balancing inside tags;
// comments end at the first "#}"). The X1 case shows that even without the
// backslash rule the hidden statement reaches the allow-list checks.
func TestJinjaScanTags(t *testing.T) {
	type tag = scannedTag
	for _, c := range []struct {
		name, text string
		want       []tag
	}{
		{"X1", `{% do c1.environment.add_env("X", "a\") %}{#") %}{% do c1.set_privileged(true) %}{# #}`,
			[]tag{{'%', `do c1.environment.add_env("X", "a\") %}{#")`}, {'%', "do c1.set_privileged(true)"}, {'#', " "}}},
		{"X1q", `{% do f('a\') %}{#') %}{% do c1.set_privileged(true) %}{# #}`,
			[]tag{{'%', `do f('a\') %}{#')`}, {'%', "do c1.set_privileged(true)"}, {'#', " "}}},
		{"end inside a string", `{% do f("%}{% do x() %}") %}`, []tag{{'%', `do f("%}{% do x() %}")`}}},
		{"end inside brackets", `{% do f({"a": 1}) %}`, []tag{{'%', `do f({"a": 1})`}}},
		{"expression with a dict", `{{ {"a": {"b": 1}} }}`, []tag{{'{', `{"a": {"b": 1}}`}}},
		{"comment hides a statement, as in Jinja", `{# {% do x() %} #}`, []tag{{'#', ` {% do x() %} `}}},
		{"whitespace control", "{%- do x() -%}\n{%+ do y() %}", []tag{{'%', "do x()"}, {'%', "do y()"}}},
	} {
		got, _, err := scanTags(c.text)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: scanTags = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	for _, bad := range []string{`{% do f("x) %}`, `{% do f( %}`, `{# x`, `{% do f(] %}`} {
		if _, _, err := scanTags(bad); err == nil {
			t.Errorf("scanTags(%q) succeeded", bad)
		}
	}
	// Without the backslash rule, the allow-list still sees and rejects the
	// statement X1 hides.
	if errs := record(t, func(tb testing.TB) {
		tags, _, _ := scanTags(`{% do c1.environment.add_env("X", "a\") %}{#") %}{% do c1.set_privileged(true) %}{# #}`)
		if len(tags) < 2 || tags[1].body != "do c1.set_privileged(true)" {
			tb.Errorf("X1: the hidden statement was not found")
			return
		}
		checkTemplate(tb, "X1", "{% "+tags[1].body+" %}\n{{ tpl.render() | tojson }}\n", agentPolicy)
	}); len(errs) == 0 {
		t.Error("X1: the hidden statement passed the allow-list")
	}
}
