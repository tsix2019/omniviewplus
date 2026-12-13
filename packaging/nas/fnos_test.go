package nas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const fnosDir = "packaging/fnos"

var fnosScripts = []string{
	"main", "install_init", "install_callback", "upgrade_init", "upgrade_callback",
	"uninstall_init", "uninstall_callback", "config_init", "config_callback",
}

// fnosManifest reads the key=value lines of an fnOS manifest.
func fnosManifest(t *testing.T, app string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(readRepoFile(t, fnosDir+"/"+app+"/manifest"))), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != k || k == "" {
			t.Fatalf("%s/manifest: line %q is not key=value", app, line)
		}
		if _, dup := m[k]; dup {
			t.Errorf("%s/manifest: %s twice", app, k)
		}
		m[k] = v
	}
	return m
}

func TestFnOSPackages(t *testing.T) {
	for _, app := range []string{"hub", "agent"} {
		name := "omniviewplus-" + app
		m := fnosManifest(t, app)
		for key, want := range map[string]string{
			"appname": name, "version": "@VERSION@", "source": "thirdparty",
			"platform": "all", "maintainer": "tsix2019", "ctl_stop": "true",
		} {
			if m[key] != want {
				t.Errorf("%s/manifest: %s = %q, want %q", app, key, m[key], want)
			}
		}
		for _, f := range []string{"ICON.PNG", "ICON_256.PNG", "app/docker/docker-compose.yaml"} {
			if _, err := os.Stat(repoPath(fnosDir + "/" + app + "/" + f)); err != nil {
				t.Errorf("%s: %v", app, err)
			}
		}
		for _, s := range fnosScripts {
			if !strings.HasPrefix(string(readRepoFile(t, fnosDir+"/"+app+"/cmd/"+s)), "#!/bin/sh\n") {
				t.Errorf("%s/cmd/%s does not start with #!/bin/sh", app, s)
			}
		}

		var priv struct {
			Defaults struct {
				RunAs string `json:"run-as"`
			} `json:"defaults"`
		}
		if err := json.Unmarshal(readRepoFile(t, fnosDir+"/"+app+"/config/privilege"), &priv); err != nil || priv.Defaults.RunAs != "package" {
			t.Errorf("%s/config/privilege: run-as = %q (%v)", app, priv.Defaults.RunAs, err)
		}
		var res struct {
			DockerProject struct {
				Projects []struct{ Name, Path string } `json:"projects"`
			} `json:"docker-project"`
		}
		if err := json.Unmarshal(readRepoFile(t, fnosDir+"/"+app+"/config/resource"), &res); err != nil ||
			len(res.DockerProject.Projects) != 1 || res.DockerProject.Projects[0].Name != name || res.DockerProject.Projects[0].Path != "docker" {
			t.Errorf("%s/config/resource: %+v (%v), want one project %s at docker", app, res, err, name)
		}
		entries, err := os.ReadDir(repoPath(fnosDir + "/" + app + "/wizard"))
		if err != nil || len(entries) == 0 {
			t.Errorf("%s/wizard must exist and hold at least one wizard (%v)", app, err)
		}
	}

	hub := fnosManifest(t, "hub")
	if hub["desktop_uidir"] != "ui" || hub["desktop_applaunchname"] != "omniviewplus-hub.main" || hub["service_port"] != "4399" {
		t.Errorf("hub/manifest: desktop entry or port wrong: %v", hub)
	}
	agent := fnosManifest(t, "agent")
	if _, ok := agent["desktop_uidir"]; ok {
		t.Error("agent/manifest: the agent has no desktop entry, so no desktop_uidir")
	}
	// The agent container is unprivileged and gets no Docker socket by
	// default (decision P3-g); the description must not say otherwise.
	if d := agent["desc"]; claimsPrivileged(d) || !strings.Contains(d, "unprivileged") {
		t.Errorf("agent/manifest: desc = %q, want it to say the container is unprivileged", d)
	}
}

func TestFnOSCompose(t *testing.T) {
	const hubFile = fnosDir + "/hub/app/docker/docker-compose.yaml"
	hc := loadCompose(t, hubFile)
	h := service(t, hubFile, hc, "hub")
	checkHub(t, hubFile, h)
	if h.Image != hubImage+"@VERSION@" || h.ContainerName != "omniviewplus-hub" || !slices.Equal(h.Ports, []string{"${TRIM_SERVICE_PORT}:4399"}) {
		t.Errorf("%s: image %q, container %q, ports %v", hubFile, h.Image, h.ContainerName, h.Ports)
	}
	for _, k := range []string{"OVP_PUBLIC_URL", "OVP_TRUSTED_PROXIES", "OVP_UPDATE_CHECK"} {
		if _, ok := h.Environment[k]; !ok {
			t.Errorf("%s: %s is not listed", hubFile, k)
		}
	}

	const agentFile = fnosDir + "/agent/app/docker/docker-compose.yaml"
	ac := loadCompose(t, agentFile)
	a := service(t, agentFile, ac, "agent")
	checkAgent(t, agentFile, a)
	checkSocketOptIn(t, agentFile)
	if a.Image != agentImage+"@VERSION@" || a.ContainerName != "omniviewplus-agent" || !slices.Equal(a.EnvFile, []string{"${TRIM_PKGVAR}/agent.env"}) {
		t.Errorf("%s: image %q, container %q, env_file %v", agentFile, a.Image, a.ContainerName, a.EnvFile)
	}
	// The hub address and the tokens come from agent.env only.
	for _, k := range []string{"OVP_HUB", "OVP_TOKEN", "OVP_ENROLL_TOKEN", "OVP_NAME"} {
		if _, ok := a.Environment[k]; ok {
			t.Errorf("%s: %s is set in environment, which would override agent.env", agentFile, k)
		}
	}
	for file, c := range map[string]composeFile{hubFile: hc, agentFile: ac} {
		if len(c.Services) != 1 || c.Name != "" {
			t.Errorf("%s: services %d, name %q; want one service and the project name from config/resource", file, len(c.Services), c.Name)
		}
	}
	for _, app := range []string{"hub", "agent"} {
		main := string(readRepoFile(t, fnosDir+"/"+app+"/cmd/main"))
		if !strings.Contains(main, "CONTAINER=omniviewplus-"+app+"\n") {
			t.Errorf("%s/cmd/main checks the wrong container", app)
		}
	}
}

func TestFnOSDesktopEntry(t *testing.T) {
	var cfg map[string]map[string]struct {
		Title, Icon, Type, Protocol, Port, URL string
		AllUsers                               bool `json:"allUsers"`
	}
	if err := json.Unmarshal(readRepoFile(t, fnosDir+"/hub/app/ui/config"), &cfg); err != nil {
		t.Fatal(err)
	}
	e, ok := cfg[".url"]["omniviewplus-hub.main"]
	if !ok || e.Type != "url" || e.Port != "4399" || e.URL != "/" || e.Icon != "images/icon_{0}.png" || !e.AllUsers {
		t.Errorf("app/ui/config entry = %+v", e)
	}
	for _, size := range []string{"64", "256"} {
		if _, err := os.Stat(repoPath(fnosDir + "/hub/app/ui/images/icon_" + size + ".png")); err != nil {
			t.Error(err)
		}
	}
}

type fnosWizardItem struct {
	Type     string `json:"type"`
	Field    string `json:"field"`
	HelpText string `json:"helpText"`
	Rules    []struct {
		Required bool   `json:"required"`
		Pattern  string `json:"pattern"`
	} `json:"rules"`
}

func fnosWizard(t *testing.T, rel string) []fnosWizardItem {
	t.Helper()
	var steps []struct {
		StepTitle string           `json:"stepTitle"`
		Items     []fnosWizardItem `json:"items"`
	}
	if err := json.Unmarshal(readRepoFile(t, fnosDir+"/"+rel), &steps); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	var items []fnosWizardItem
	for _, s := range steps {
		if s.StepTitle == "" {
			t.Errorf("%s: a step has no stepTitle", rel)
		}
		items = append(items, s.Items...)
	}
	return items
}

func TestFnOSWizards(t *testing.T) {
	fields := func(rel string) []string {
		var out []string
		for _, it := range fnosWizard(t, rel) {
			if it.Field != "" {
				out = append(out, it.Field)
			}
		}
		slices.Sort(out)
		return out
	}
	want := []string{"wizard_enroll_token", "wizard_hub", "wizard_name", "wizard_token"}
	for _, rel := range []string{"agent/wizard/install", "agent/wizard/config"} {
		if got := fields(rel); !slices.Equal(got, want) {
			t.Errorf("%s: fields %v, want %v", rel, got, want)
		}
		// The wizard's patterns match what install_callback accepts.
		patterns := map[string]*regexp.Regexp{}
		for _, it := range fnosWizard(t, rel) {
			for _, r := range it.Rules {
				if r.Pattern != "" {
					patterns[it.Field] = regexp.MustCompile(r.Pattern)
				}
			}
		}
		for field, cases := range map[string]map[string]bool{
			"wizard_hub": {
				"https://mon.example.com": true, "http://10.0.0.2:4399": true,
				"https://admin:pw@mon.example.com": false, "mon.example.com": false,
				"https://mon.example.com/ x": false, "https://a'b": false,
			},
			"wizard_enroll_token": {"ovp_enr_abc-_9": true, "": true, "a b": false, "a'b": false},
			"wizard_token":        {"ovp_dev_abc": true, "": true, "a$b": false},
			"wizard_name":         {"客厅 NAS #1 $x \"y\"": true, "": true, "it's": false, `a\b`: false, "a\nb": false},
		} {
			re := patterns[field]
			if re == nil {
				t.Errorf("%s: %s has no pattern", rel, field)
				continue
			}
			for v, ok := range cases {
				if re.MatchString(v) != ok {
					t.Errorf("%s: %s pattern %q on %q = %v, want %v", rel, field, re, v, !ok, ok)
				}
			}
		}
		var help string
		for _, it := range fnosWizard(t, rel) {
			help += it.HelpText
		}
		if claimsPrivileged(help) {
			t.Errorf("%s: the container is not privileged (P3-g)", rel)
		}
		if rel == "agent/wizard/install" {
			for _, w := range []string{"Add device", "New enrollment token", "添加设备", "新建注册令牌"} {
				if !strings.Contains(help, w) {
					t.Errorf("%s: the tips do not mention %q", rel, w)
				}
			}
		}
		if rel == "agent/wizard/config" && !strings.Contains(help, "same hub") {
			t.Errorf("%s: must say that only the same hub address keeps the device without a token", rel)
		}
	}
	for _, rel := range []string{"agent/wizard/uninstall", "hub/wizard/uninstall"} {
		if got := fields(rel); len(got) != 0 {
			t.Errorf("%s: only tips expected, got fields %v", rel, got)
		}
	}
}

// claimsPrivileged reports whether a text says the container is privileged
// ("unprivileged" and "无特权" are fine).
func claimsPrivileged(s string) bool {
	s = strings.NewReplacer("unprivileged", "", "无特权", "").Replace(s)
	return strings.Contains(s, "privileged container") || strings.Contains(s, "特权容器")
}

func fnosBase(v string) []string {
	return []string{"TRIM_PKGVAR=" + v, "TRIM_TEMP_LOGFILE=" + filepath.Join(v, "message")}
}

func TestFnOSAgentEnvFile(t *testing.T) {
	needShell(t, "mktemp")
	v := t.TempDir()
	envFile := filepath.Join(v, "agent.env")
	base := fnosBase(v)
	callback := fnosDir + "/agent/cmd/install_callback"

	env := append(slices.Clone(base), "TRIM_APP_STATUS=INSTALL", "wizard_hub=https://mon.example.com",
		"wizard_enroll_token=ovp_enr_abc", "wizard_token=", `wizard_name=客厅 NAS #1 $HOME "x"`)
	out, err := runScript(t, env, callback)
	if err != nil {
		t.Fatalf("install_callback: %v\n%s", err, out)
	}
	if strings.Contains(out, "ovp_enr_abc") {
		t.Errorf("install_callback printed the token:\n%s", out)
	}
	got, _ := os.ReadFile(envFile)
	// Single-quoted values are taken literally by Compose: no ${...}
	// interpolation, no comment stripping.
	if want := "OVP_HUB='https://mon.example.com'\nOVP_ENROLL_TOKEN='ovp_enr_abc'\nOVP_NAME='客厅 NAS #1 $HOME \"x\"'\n"; string(got) != want {
		t.Errorf("agent.env = %q, want %q", got, want)
	}
	if st, _ := os.Stat(envFile); st.Mode().Perm() != 0o600 {
		t.Errorf("agent.env mode = %v, want 0600", st.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(v, ".agent.env.*")); len(left) > 0 {
		t.Errorf("install_callback left %v", left)
	}

	// An upgrade has no answers and keeps the file; a configuration change
	// may leave the tokens empty.
	if out, err := runScript(t, append(slices.Clone(base), "TRIM_APP_STATUS=UPGRADE"), fnosDir+"/agent/cmd/upgrade_callback"); err != nil {
		t.Fatalf("upgrade_callback: %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(envFile); string(after) != string(got) {
		t.Errorf("upgrade changed agent.env to %q", after)
	}
	if out, err := runScript(t, append(slices.Clone(base), "TRIM_APP_STATUS=CONFIG", "wizard_hub=https://new.example.com", "wizard_token=ovp_dev_xyz"), fnosDir+"/agent/cmd/config_callback"); err != nil {
		t.Fatalf("config_callback: %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(envFile); string(after) != "OVP_HUB='https://new.example.com'\nOVP_TOKEN='ovp_dev_xyz'\n" {
		t.Errorf("after the configuration change agent.env = %q", after)
	}
	if out, err := runScript(t, append(slices.Clone(base), "TRIM_APP_STATUS=CONFIG", "wizard_hub=https://new.example.com"), fnosDir+"/agent/cmd/config_callback"); err != nil {
		t.Fatalf("config_callback without a token: %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(envFile); string(after) != "OVP_HUB='https://new.example.com'\n" {
		t.Errorf("after the configuration change without a token agent.env = %q", after)
	}

	if err := os.Remove(envFile); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(t, append(slices.Clone(base), "TRIM_APP_STATUS=UPGRADE"), fnosDir+"/agent/cmd/upgrade_callback"); err == nil {
		t.Error("upgrade_callback succeeded although agent.env is missing")
	}
}

func TestFnOSAgentEnvFileValidation(t *testing.T) {
	needShell(t, "mktemp")
	good := []string{"TRIM_APP_STATUS=INSTALL", "wizard_hub=https://mon.example.com", "wizard_enroll_token=ovp_enr_abc", "wizard_token=", "wizard_name="}
	for _, tc := range []struct {
		name string
		env  []string
		msg  string
	}{
		{"no token", []string{"wizard_enroll_token="}, "enrollment token"},
		{"no hub", []string{"wizard_hub="}, "hub address"},
		{"no scheme", []string{"wizard_hub=mon.example.com"}, "http://"},
		{"user info", []string{"wizard_hub=https://admin:s3cret@mon.example.com"}, "user name or password"},
		{"quote in hub", []string{"wizard_hub=https://mon.example.com/'x"}, "http://"},
		{"newline in hub", []string{"wizard_hub=https://mon.example.com\nOVP_TOKEN=x"}, "http://"},
		{"bad token", []string{"wizard_enroll_token=ovp_enr_a'b"}, "token"},
		{"newline in name", []string{"wizard_name=nas\nOVP_TOKEN=x"}, "name"},
		{"quote in name", []string{"wizard_name=it's"}, "name"},
		{"backslash in name", []string{`wizard_name=a\`}, "name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := t.TempDir()
			env := with(append(fnosBase(v), good...), tc.env...)
			for _, script := range []string{"install_callback", "config_callback"} {
				out, err := runScript(t, env, fnosDir+"/agent/cmd/"+script)
				if err == nil {
					t.Errorf("%s accepted it", script)
				}
				msg, _ := os.ReadFile(filepath.Join(v, "message"))
				if !strings.Contains(string(msg), tc.msg) {
					t.Errorf("%s: message = %q, want it to mention %q", script, msg, tc.msg)
				}
				for _, secret := range []string{"s3cret", "mon.example.com", "ovp_enr_a", "OVP_TOKEN=x"} {
					if strings.Contains(out, secret) || strings.Contains(string(msg), secret) {
						t.Errorf("%s repeated %q:\n%s\n%s", script, secret, out, msg)
					}
				}
				if _, err := os.Stat(filepath.Join(v, "agent.env")); !os.IsNotExist(err) {
					t.Errorf("%s wrote agent.env", script)
				}
				if tc.name == "no token" {
					break // a configuration change may keep the saved device token
				}
			}
		})
	}
}

func TestFnOSOtherScripts(t *testing.T) {
	needShell(t)
	for _, app := range []string{"hub", "agent"} {
		for _, s := range fnosScripts {
			if s == "main" || (app == "agent" && strings.HasSuffix(s, "_callback") && s != "uninstall_callback") {
				continue
			}
			if out, err := runScript(t, fnosBase(t.TempDir()), fnosDir+"/"+app+"/cmd/"+s); err != nil {
				t.Errorf("%s/cmd/%s: %v\n%s", app, s, err, out)
			}
		}
		for arg, code := range map[string]int{"start": 0, "stop": 0, "bogus": 1} {
			_, err := runScript(t, nil, fnosDir+"/"+app+"/cmd/main", arg)
			got := 0
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				got = ee.ExitCode()
			}
			if got != code {
				t.Errorf("%s/cmd/main %s: exit %d (%v), want %d", app, arg, got, err, code)
			}
		}
	}
}

func TestFnpackChecksumFile(t *testing.T) {
	b := string(readRepoFile(t, fnosDir+"/fnpack.sha256"))
	if !regexp.MustCompile(`^[0-9a-f]{64}\n$`).MatchString(b) {
		t.Errorf("fnpack.sha256 = %q, want one line of 64 lower-case hex digits", b)
	}
	// All zeros is the placeholder until a maintainer records the checksum
	// of the pinned fnpack; build.sh refuses it (TestFnOSBuildVerifiesFnpack).
	if b == strings.Repeat("0", 64)+"\n" {
		t.Log("fnpack.sha256 is still the all-zero placeholder: fnOS packages cannot be built yet")
	}
}

// fnosFakeFnpack writes <appname>.fpk holding its arguments, the file modes
// of the cmd scripts and the files whose version build.sh must have filled
// in. It also leaves a mark next to itself, so a test can tell it ran.
const fnosFakeFnpack = `#!/bin/sh
[ "$1" = build ] || exit 2
: >"$FAKE_FNPACK_RAN"
name=$(sed -n 's/^appname=//p' manifest)
{ printf 'args=%s\n' "$*"; ls -l cmd | sed -n 's/^\(-[rwx-]*\).* \([a-z_]*\)$/mode \2 \1/p'; cat manifest app/docker/docker-compose.yaml; } >"$name.fpk"
`

// fnosCopy copies packaging/fnos into a new directory, with fnpack.sha256
// holding sum, and returns the path of its build.sh. build.sh refuses to
// run an fnpack whose checksum does not match that file, and the repository
// file is a placeholder, so the tests run a copy.
func fnosCopy(t *testing.T, sum string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "fnos")
	src := repoPath(fnosDir)
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "fnpack.sha256"), []byte(sum+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dst, "build.sh")
}

func TestFnOSBuildScript(t *testing.T) {
	needShell(t, "sed", "find", "mktemp", "sha256sum", "cut")
	dir := t.TempDir()
	fnpack := filepath.Join(dir, "fnpack")
	writeExecutable(t, fnpack, fnosFakeFnpack)
	sum := sha256.Sum256([]byte(fnosFakeFnpack))
	build := fnosCopy(t, hex.EncodeToString(sum[:]))
	ran := filepath.Join(dir, "ran")
	base := []string{"FNPACK=" + fnpack, "FAKE_FNPACK_RAN=" + ran}

	for _, args := range [][]string{{"1.2", dir}, {"0.5.0-rc.1", dir}, {"1.2.3"}} {
		out, err := runFile(t, base, build, args...)
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 2 {
			t.Errorf("build.sh %v: %v, want exit status 2:\n%s", args, err, out)
		}
	}

	out, err := runFile(t, append(slices.Clone(base), "FNOS_DEVELOPER_KEY=", "FNOS_DEVELOPER_CRT="), build, "1.2.3", filepath.Join(dir, "unsigned"))
	if err != nil {
		t.Fatalf("build.sh: %v\n%s", err, out)
	}
	var want []string
	for _, app := range []string{"hub", "agent"} {
		want = append(want, filepath.Join(dir, "unsigned", "omniviewplus-"+app+"_1.2.3_fnos_unsigned.fpk"))
	}
	if got := strings.Fields(out); !slices.Equal(got, want) {
		t.Errorf("build.sh printed %q, want %q", got, want)
	}
	for i, app := range []string{"hub", "agent"} {
		b, err := os.ReadFile(want[i])
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []string{"args=build --nosign\n", "version=1.2.3\n", "omniviewplus-" + app + ":1.2.3\n", "mode main -rwxr-xr-x\n", "mode install_callback -rwxr-xr-x\n"} {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s package lacks %q:\n%s", app, w, b)
			}
		}
		if strings.Contains(string(b), "@VERSION@") {
			t.Errorf("%s package still contains @VERSION@", app)
		}
	}

	env := append(slices.Clone(base), "FNOS_DEVELOPER_KEY=/k/developer.key", "FNOS_DEVELOPER_CRT=/k/developer.crt")
	if out, err := runFile(t, env, build, "1.2.3", filepath.Join(dir, "signed")); err != nil {
		t.Fatalf("build.sh (signed): %v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "signed", "omniviewplus-hub_1.2.3_fnos.fpk"))
	if err != nil || !strings.Contains(string(b), "args=build --key /k/developer.key --cert /k/developer.crt\n") {
		t.Errorf("signed build: %v\n%s", err, b)
	}
	// Only one of the two set: unsigned, never a half-configured signature.
	if out, err := runFile(t, append(slices.Clone(base), "FNOS_DEVELOPER_KEY=/k/developer.key", "FNOS_DEVELOPER_CRT="), build, "1.2.3", filepath.Join(dir, "half")); err != nil || !strings.Contains(out, "_fnos_unsigned.fpk") {
		t.Errorf("build.sh with only a key: %v\n%s", err, out)
	}
}

// TestFnOSBuildVerifiesFnpack checks that build.sh runs fnpack only when its
// SHA-256 equals fnpack.sha256, and never while that file holds the
// all-zero placeholder (the repository's state until a maintainer records
// the checksum).
func TestFnOSBuildVerifiesFnpack(t *testing.T) {
	needShell(t, "sed", "find", "mktemp", "sha256sum", "cut")
	dir := t.TempDir()
	fnpack := filepath.Join(dir, "fnpack")
	writeExecutable(t, fnpack, fnosFakeFnpack)
	ran := filepath.Join(dir, "ran")
	env := []string{"FNPACK=" + fnpack, "FAKE_FNPACK_RAN=" + ran}
	other := sha256.Sum256([]byte("another fnpack"))
	for name, build := range map[string]string{
		"repository placeholder": repoPath(fnosDir + "/build.sh"),
		"all zeros":              fnosCopy(t, strings.Repeat("0", 64)),
		"other checksum":         fnosCopy(t, hex.EncodeToString(other[:])),
		"not a checksum":         fnosCopy(t, "abc"),
		"upper case":             fnosCopy(t, strings.ToUpper(hex.EncodeToString(other[:]))),
	} {
		out, err := runFile(t, env, build, "1.2.3", filepath.Join(dir, "out"))
		if err == nil {
			t.Errorf("%s: build.sh succeeded:\n%s", name, out)
		}
		if _, err := os.Stat(ran); !os.IsNotExist(err) {
			t.Errorf("%s: fnpack ran without a matching checksum", name)
			os.Remove(ran)
		}
		if !strings.Contains(out, "fnpack.sha256") {
			t.Errorf("%s: the message does not name fnpack.sha256:\n%s", name, out)
		}
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, "out", "*.fpk")); len(entries) > 0 {
		t.Errorf("a refused build wrote %v", entries)
	}
}
