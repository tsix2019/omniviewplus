package nas

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/config"
)

const spkDir = "packaging/synology/spk"

// spkScripts are the scripts DSM runs. common holds the functions they share.
var spkScripts = []string{"preinst", "postinst", "preuninst", "postuninst", "preupgrade", "postupgrade", "start-stop-status"}

// spkReadTar returns the members of a tar stream in order, the contents of
// the regular files and the permission bits of every member.
func spkReadTar(t *testing.T, r io.Reader) (names []string, files map[string][]byte, modes map[string]int64, headers map[string]*tar.Header) {
	t.Helper()
	files, modes, headers = map[string][]byte{}, map[string]int64{}, map[string]*tar.Header{}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return names, files, modes, headers
		}
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")
		names = append(names, name)
		modes[name] = h.Mode & 0o7777
		headers[name] = h
		if h.Typeflag == tar.TypeReg {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = b
		}
	}
}

// spkParseINFO reads the key="value" lines of an INFO file.
func spkParseINFO(t *testing.T, b []byte) map[string]string {
	t.Helper()
	re := regexp.MustCompile(`^([a-z_]+)="([^"]*)"$`)
	info := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		m := re.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("INFO line %q is not key=\"value\"", line)
		}
		if _, dup := info[m[1]]; dup {
			t.Errorf("INFO has %s twice", m[1])
		}
		info[m[1]] = m[2]
	}
	return info
}

// spkBuild runs build.sh with a fake agent and returns the path of the spk.
func spkBuild(t *testing.T, env []string, version, arch string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "ovp-agent")
	writeExecutable(t, bin, fakeAgent)
	out, err := runScript(t, env, spkDir+"/build.sh", version, arch, bin, filepath.Join(dir, "out"))
	if err != nil {
		t.Fatalf("build.sh: %v\n%s", err, out)
	}
	spk := filepath.Join(dir, "out", "omniviewplus-agent_"+version+"_synology_"+arch+".spk")
	if strings.TrimSpace(out) != spk {
		t.Errorf("build.sh printed %q, want %q", strings.TrimSpace(out), spk)
	}
	return spk
}

var spkTools = []string{"tar", "gzip", "md5sum", "mktemp", "find", "wc", "sort"}

func TestSPKBuild(t *testing.T) {
	needShell(t, spkTools...)
	spk := spkBuild(t, []string{"SOURCE_DATE_EPOCH="}, "1.2.3", "aarch64")
	f, err := os.Open(spk)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	names, files, modes, headers := spkReadTar(t, f)

	if len(names) == 0 || names[0] != "INFO" {
		t.Fatalf("first member is not INFO: %v", names)
	}
	for _, want := range []string{
		"INFO", "package.tgz", "LICENSE", "PACKAGE_ICON.PNG", "PACKAGE_ICON_256.PNG",
		"conf/privilege", "conf/resource", "scripts/common",
		"WIZARD_UIFILES/install_uifile", "WIZARD_UIFILES/install_uifile_chs",
		"WIZARD_UIFILES/uninstall_uifile", "WIZARD_UIFILES/uninstall_uifile_chs",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("spk lacks %s", want)
		}
	}
	for _, s := range append(slices.Clone(spkScripts), "common") {
		if modes["scripts/"+s] != 0o755 {
			t.Errorf("scripts/%s: mode %o, want 755", s, modes["scripts/"+s])
		}
	}
	for name, h := range headers {
		if h.Uid != 0 || h.Gid != 0 || !h.ModTime.Equal(time.Unix(0, 0)) {
			t.Errorf("%s: owner %d:%d, mtime %v; want 0:0 and the epoch (reproducible)", name, h.Uid, h.Gid, h.ModTime)
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			t.Errorf("%s: type %c; the spk holds only files and directories", name, h.Typeflag)
		}
		want := int64(0o644)
		if h.Typeflag == tar.TypeDir || strings.HasPrefix(name, "scripts/") {
			want = 0o755
		}
		if modes[name] != want {
			t.Errorf("%s: mode %o, want %o", name, modes[name], want)
		}
	}

	info := spkParseINFO(t, files["INFO"])
	for key, want := range map[string]string{
		"package":    "OmniViewPlusAgent",
		"version":    "1.2.3-0001",
		"os_min_ver": "7.0-40000",
		"maintainer": "tsix2019",
		"arch":       "armada37xx rtd1296 rtd1619 rtd1619b",
		"ctl_stop":   "yes",
	} {
		if info[key] != want {
			t.Errorf("INFO %s = %q, want %q", key, info[key], want)
		}
	}
	for _, key := range []string{"displayname", "description", "description_chs", "extractsize"} {
		if info[key] == "" {
			t.Errorf("INFO %s is empty", key)
		}
	}
	sum := md5.Sum(files["package.tgz"])
	if info["checksum"] != hex.EncodeToString(sum[:]) {
		t.Errorf("INFO checksum = %q, want the MD5 of package.tgz", info["checksum"])
	}

	gz, err := gzip.NewReader(bytes.NewReader(files["package.tgz"]))
	if err != nil {
		t.Fatal(err)
	}
	_, target, targetModes, targetHeaders := spkReadTar(t, gz)
	if string(target["bin/ovp-agent"]) != fakeAgent || targetModes["bin/ovp-agent"] != 0o755 {
		t.Errorf("package.tgz: bin/ovp-agent missing, different or not 0755 (mode %o)", targetModes["bin/ovp-agent"])
	}
	for _, want := range []string{"LICENSE", "NOTICE"} {
		if _, ok := target[want]; !ok {
			t.Errorf("package.tgz lacks %s", want)
		}
	}
	// Decision P3-ac: the marker next to the binary tells "ovp-agent update"
	// and diagnose run from a shell that the package owns the binary.
	if m := "bin/.install-type"; string(target[m]) != "package\n" || targetModes[m] != 0o644 {
		t.Errorf("package.tgz: %s = %q (mode %o), want \"package\\n\" with mode 0644", m, target[m], targetModes[m])
	}
	size := 0
	for name, h := range targetHeaders {
		size += len(target[name])
		if h.Uid != 0 || h.Gid != 0 || !h.ModTime.Equal(time.Unix(0, 0)) {
			t.Errorf("package.tgz %s: owner %d:%d, mtime %v", name, h.Uid, h.Gid, h.ModTime)
		}
	}
	// extractsize is the size of the files in KiB, independent of the build
	// machine's file system.
	if want := strconv.Itoa((size + 1023) / 1024); info["extractsize"] != want {
		t.Errorf("INFO extractsize = %q, want %s", info["extractsize"], want)
	}
}

// TestSPKBuildReproducible builds twice, with different umasks, and expects
// the same bytes.
func TestSPKBuildReproducible(t *testing.T) {
	needShell(t, spkTools...)
	a, err := os.ReadFile(spkBuild(t, []string{"SOURCE_DATE_EPOCH="}, "1.2.3", "x86_64"))
	if err != nil {
		t.Fatal(err)
	}
	// build.sh is run through a wrapper that sets a different umask.
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "build-umask.sh")
	writeExecutable(t, wrapper, "umask 077\nexec sh \"$@\"\n")
	bin := filepath.Join(dir, "ovp-agent")
	writeExecutable(t, bin, fakeAgent)
	out, err := runFile(t, []string{"SOURCE_DATE_EPOCH="}, wrapper, repoPath(spkDir+"/build.sh"), "1.2.3", "x86_64", bin, filepath.Join(dir, "out"))
	if err != nil {
		t.Fatalf("build.sh: %v\n%s", err, out)
	}
	b, err := os.ReadFile(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Error("two builds of the same input differ")
	}
}

func TestSPKBuildRejectsBadInput(t *testing.T) {
	needShell(t, spkTools...)
	dir := t.TempDir()
	bin := filepath.Join(dir, "ovp-agent")
	writeExecutable(t, bin, fakeAgent)
	for _, args := range [][]string{
		{"1.2", "x86_64", bin, dir},
		{"0.5.0-rc.1", "x86_64", bin, dir}, // DSM versions are numeric: no pre-releases
		{"1.2.3", "mips", bin, dir},
		{"1.2.3", "armv7", filepath.Join(dir, "missing"), dir},
		{"1.2.3", "armv7", bin},
	} {
		out, err := runScript(t, nil, spkDir+"/build.sh", args...)
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 2 {
			t.Errorf("build.sh %v: %v, want exit status 2:\n%s", args, err, out)
		}
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, "*.spk")); len(entries) > 0 {
		t.Errorf("a rejected build wrote %v", entries)
	}
}

func TestSPKConfFiles(t *testing.T) {
	var priv struct {
		Defaults struct {
			RunAs string `json:"run-as"`
		} `json:"defaults"`
	}
	if err := json.Unmarshal(readRepoFile(t, spkDir+"/conf/privilege"), &priv); err != nil || priv.Defaults.RunAs != "package" {
		t.Errorf("conf/privilege: run-as = %q (%v), want package", priv.Defaults.RunAs, err)
	}
	var resource map[string]any
	if err := json.Unmarshal(readRepoFile(t, spkDir+"/conf/resource"), &resource); err != nil {
		t.Errorf("conf/resource: %v", err)
	}

	type subitem struct {
		Key       string `json:"key"`
		Validator *struct {
			Regex *struct {
				Expr string `json:"expr"`
			} `json:"regex"`
		} `json:"validator"`
	}
	type step struct {
		StepTitle string `json:"step_title"`
		Items     []struct {
			Type     string    `json:"type"`
			Desc     string    `json:"desc"`
			Subitems []subitem `json:"subitems"`
		} `json:"items"`
	}
	read := func(file string) ([]step, string) {
		b := readRepoFile(t, spkDir+"/WIZARD_UIFILES/"+file)
		var steps []step
		if err := json.Unmarshal(b, &steps); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		return steps, string(b)
	}
	keysOf := func(file string) []string {
		steps, _ := read(file)
		var keys []string
		for _, s := range steps {
			if s.StepTitle == "" {
				t.Errorf("%s: a step has no step_title", file)
			}
			for _, it := range s.Items {
				for _, sub := range it.Subitems {
					keys = append(keys, sub.Key)
				}
			}
		}
		slices.Sort(keys)
		return keys
	}
	install := []string{"wizard_enroll_token", "wizard_hub", "wizard_name", "wizard_token"}
	uninstall := []string{"wizard_delete_data", "wizard_keep_data"}
	for file, want := range map[string][]string{
		"install_uifile": install, "install_uifile_chs": install,
		"uninstall_uifile": uninstall, "uninstall_uifile_chs": uninstall,
	} {
		if got := keysOf(file); !slices.Equal(got, want) {
			t.Errorf("%s: keys %v, want %v", file, got, want)
		}
	}

	// The install wizards validate what the scripts validate again, and use
	// the panel's real wording: Add device gives a device token, New
	// enrollment token an enrollment token (preflight A11).
	for _, file := range []string{"install_uifile", "install_uifile_chs"} {
		steps, text := read(file)
		regex := map[string]string{}
		for _, s := range steps {
			for _, it := range s.Items {
				for _, sub := range it.Subitems {
					if sub.Validator != nil && sub.Validator.Regex != nil {
						regex[sub.Key] = sub.Validator.Regex.Expr
					}
				}
			}
		}
		for _, key := range []string{"wizard_hub", "wizard_token", "wizard_enroll_token", "wizard_name"} {
			if regex[key] == "" {
				t.Errorf("%s: %s has no regex validator", file, key)
			}
		}
		if !strings.Contains(regex["wizard_hub"], "@") {
			t.Errorf("%s: the hub validator %q does not reject a user name (P3-r)", file, regex["wizard_hub"])
		}
		if strings.Contains(text, "shows both") || strings.Contains(text, "creates an enrollment token") {
			t.Errorf("%s: says Add device creates an enrollment token; it gives a device token", file)
		}
	}
	for _, file := range []string{"install_uifile"} {
		_, text := read(file)
		for _, want := range []string{"Add device", "New enrollment token"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not mention %q", file, want)
			}
		}
	}
}

// spkWizard is a valid set of wizard answers for a new installation.
func spkWizard(v string) []string {
	return []string{
		"SYNOPKG_PKGVAR=" + v, "SYNOPKG_PKG_STATUS=INSTALL",
		"SYNOPKG_TEMP_LOGFILE=" + filepath.Join(v, "message"),
		"wizard_hub=https://mon.example.com", "wizard_enroll_token=ovp_enr_abc",
		"wizard_token=", "wizard_name=",
	}
}

// with replaces or adds environment entries.
func with(env []string, kv ...string) []string {
	out := slices.Clone(env)
	for _, e := range kv {
		k, _, _ := strings.Cut(e, "=")
		out = slices.DeleteFunc(out, func(x string) bool { return strings.HasPrefix(x, k+"=") })
		out = append(out, e)
	}
	return out
}

func TestSPKPostinstWritesConfig(t *testing.T) {
	needShell(t, "sed", "mktemp")
	v := t.TempDir()
	env := with(spkWizard(v), `wizard_name=NAS "1" \ $HOME`)
	out, err := runScript(t, env, spkDir+"/scripts/postinst")
	if err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	if strings.Contains(out, "ovp_enr_abc") {
		t.Errorf("postinst printed the token:\n%s", out)
	}
	b, err := os.ReadFile(filepath.Join(v, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`hub: "https://mon.example.com"`, `enroll_token: "ovp_enr_abc"`, `name: "NAS \"1\" \\ $HOME"`} {
		if !strings.Contains(string(b), "\n"+want+"\n") {
			t.Errorf("config.yaml lacks %q:\n%s", want, b)
		}
	}
	if strings.Contains(string(b), "\ntoken:") {
		t.Errorf("config.yaml contains an empty token:\n%s", b)
	}
	if st, _ := os.Stat(filepath.Join(v, "config.yaml")); st.Mode().Perm() != 0o600 {
		t.Errorf("config.yaml mode = %v, want 0600", st.Mode().Perm())
	}
	// The agent's own loader (strict: unknown keys fail) reads the values
	// back unchanged.
	cfg, err := config.Load([]string{"--config", filepath.Join(v, "config.yaml")}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("the agent cannot load config.yaml: %v", err)
	}
	if cfg.Hub != "https://mon.example.com" || cfg.EnrollToken != "ovp_enr_abc" || cfg.Token != "" || cfg.Name != `NAS "1" \ $HOME` {
		t.Errorf("the agent read hub %q, enroll_token %q, token %q, name %q", cfg.Hub, cfg.EnrollToken, cfg.Token, cfg.Name)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("the agent rejects config.yaml: %v", err)
	}
	if st, err := os.Stat(filepath.Join(v, "state")); err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Errorf("state directory: %v, %v; want a 0700 directory", st, err)
	}
	if left, _ := filepath.Glob(filepath.Join(v, ".config.yaml.*")); len(left) > 0 {
		t.Errorf("postinst left %v", left)
	}

	// An upgrade shows no wizard and keeps the file.
	before := b
	if out, err := runScript(t, []string{"SYNOPKG_PKGVAR=" + v, "SYNOPKG_PKG_STATUS=UPGRADE"}, spkDir+"/scripts/postinst"); err != nil {
		t.Fatalf("postinst (upgrade): %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(filepath.Join(v, "config.yaml")); !bytes.Equal(after, before) {
		t.Errorf("an upgrade changed config.yaml:\n%s", after)
	}

	// A device token alone.
	w := t.TempDir()
	if out, err := runScript(t, with(spkWizard(w), "wizard_enroll_token=", "wizard_token=ovp_dev_xyz"), spkDir+"/scripts/postinst"); err != nil {
		t.Fatalf("postinst: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(w, "config.yaml")); !strings.Contains(string(b), "\ntoken: \"ovp_dev_xyz\"\n") || strings.Contains(string(b), "enroll_token") {
		t.Errorf("config.yaml with a device token:\n%s", b)
	}
}

// TestSPKWizardValidation checks preinst, which stops a bad installation
// before DSM installs anything, and postinst, which checks again before it
// writes the file.
func TestSPKWizardValidation(t *testing.T) {
	needShell(t, "sed", "mktemp")
	for _, tc := range []struct {
		name string
		env  []string
		msg  string // part of the message for Package Center
	}{
		{"no token", []string{"wizard_enroll_token=", "wizard_token="}, "enrollment token"},
		{"no hub", []string{"wizard_hub="}, "hub address"},
		{"no scheme", []string{"wizard_hub=mon.example.com"}, "http://"},
		{"only a scheme", []string{"wizard_hub=https://"}, "http://"},
		{"user info", []string{"wizard_hub=https://admin:s3cret@mon.example.com"}, "user name or password"},
		{"space", []string{"wizard_hub=https://mon.example.com/ x"}, "http://"},
		{"quote", []string{`wizard_hub=https://mon.example.com/"`}, "http://"},
		{"newline in hub", []string{"wizard_hub=https://mon.example.com\nenroll_token: x"}, "http://"},
		{"bad enrollment token", []string{"wizard_enroll_token=ovp_enr_a\"b"}, "token"},
		{"bad device token", []string{"wizard_token=ovp dev"}, "token"},
		{"newline in name", []string{"wizard_name=nas\ntoken: x"}, "name"},
		{"tab in name", []string{"wizard_name=nas\tx"}, "name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, script := range []string{"preinst", "postinst"} {
				v := t.TempDir()
				env := with(spkWizard(v), tc.env...)
				out, err := runScript(t, env, spkDir+"/scripts/"+script)
				if err == nil {
					t.Errorf("%s accepted it:\n%s", script, out)
				}
				msg, _ := os.ReadFile(filepath.Join(v, "message"))
				if !strings.Contains(string(msg), tc.msg) {
					t.Errorf("%s: message for Package Center = %q, want it to mention %q", script, msg, tc.msg)
				}
				// The hub address may hold a password (P3-r) and the
				// tokens are secrets: neither is ever repeated.
				for _, secret := range []string{"s3cret", "mon.example.com", "ovp_enr_a", "ovp dev"} {
					if strings.Contains(out, secret) || strings.Contains(string(msg), secret) {
						t.Errorf("%s repeated %q:\n%s\n%s", script, secret, out, msg)
					}
				}
				if _, err := os.Stat(filepath.Join(v, "config.yaml")); !os.IsNotExist(err) {
					t.Errorf("%s wrote config.yaml", script)
				}
			}
		})
	}
}

func TestSPKPreinst(t *testing.T) {
	needShell(t)
	v := t.TempDir()
	if out, err := runScript(t, spkWizard(v), spkDir+"/scripts/preinst"); err != nil {
		t.Errorf("preinst refused an enrollment token: %v\n%s", err, out)
	}
	if out, err := runScript(t, with(spkWizard(v), "wizard_enroll_token=", "wizard_token=ovp_dev_xyz", "wizard_name=客厅 NAS #1"), spkDir+"/scripts/preinst"); err != nil {
		t.Errorf("preinst refused a device token: %v\n%s", err, out)
	}
	// A device enrolled by an earlier installation keeps its token (the
	// var directory survives an uninstall). The agent decides whether the
	// saved token belongs to this hub.
	writeExecutable(t, filepath.Join(v, "state", "state.json"), "{}")
	if out, err := runScript(t, with(spkWizard(v), "wizard_enroll_token=", "wizard_token="), spkDir+"/scripts/preinst"); err != nil {
		t.Errorf("preinst refused a reinstallation with saved state: %v\n%s", err, out)
	}
	// Upgrades show no wizard.
	if out, err := runScript(t, []string{"SYNOPKG_PKGVAR=" + t.TempDir(), "SYNOPKG_PKG_STATUS=UPGRADE"}, spkDir+"/scripts/preinst"); err != nil {
		t.Errorf("preinst refused an upgrade: %v\n%s", err, out)
	}
}

func TestSPKStartStopStatus(t *testing.T) {
	needShell(t, "nohup", "du", "tr", "cut", "tail")
	dest, v := t.TempDir(), t.TempDir()
	writeExecutable(t, filepath.Join(dest, "bin", "ovp-agent"), fakeAgent)
	env := []string{"SYNOPKG_PKGDEST=" + dest, "SYNOPKG_PKGVAR=" + v, "SYNOPKG_TEMP_LOGFILE=" + filepath.Join(v, "message")}
	script := spkDir + "/scripts/start-stop-status"

	if _, err := runScript(t, env, script, "start"); err == nil {
		t.Error("start succeeded without config.yaml")
	}
	if err := os.WriteFile(filepath.Join(v, "config.yaml"), []byte("hub: \"https://mon.example.com\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A log over 1 MiB is rotated at start.
	if err := os.WriteFile(filepath.Join(v, "ovp-agent.log"), bytes.Repeat([]byte("x"), 1100*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runScript(t, env, script, "start"); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	t.Cleanup(func() { runScript(t, env, script, "stop") })
	if _, err := runScript(t, env, script, "status"); err != nil {
		t.Errorf("status after start: %v, want exit 0", err)
	}
	if out, err := runScript(t, env, script, "start"); err != nil {
		t.Errorf("a second start: %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(dest, "bin", "fake-agent.out"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"args=run --config " + filepath.Join(v, "config.yaml"),
		"install_type=package",
		"state_dir=" + filepath.Join(v, "state"),
	} {
		if !strings.Contains(string(got), want+"\n") {
			t.Errorf("the agent was started without %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(v, "ovp-agent.log.1")); err != nil {
		t.Errorf("the large log was not rotated: %v", err)
	}
	if st, err := os.Stat(filepath.Join(v, "ovp-agent.log")); err != nil || st.Mode().Perm()&0o007 != 0 {
		t.Errorf("ovp-agent.log: %v, %v; want no access for others", st, err)
	}

	start := time.Now()
	if out, err := runScript(t, env, script, "stop"); err != nil {
		t.Fatalf("stop: %v\n%s", err, out)
	}
	if time.Since(start) > 8*time.Second {
		t.Errorf("stop took %v", time.Since(start))
	}
	if _, err := os.Stat(filepath.Join(v, "ovp-agent.pid")); !os.IsNotExist(err) {
		t.Error("stop left the pid file")
	}
	_, err = runScript(t, env, script, "status")
	if ee, ok := err.(interface{ ExitCode() int }); !ok || ee.ExitCode() != 3 {
		t.Errorf("status after stop: %v, want exit status 3", err)
	}
}

// TestSPKStatusAnySpelling checks that start, status and stop recognise the
// running agent however SYNOPKG_PKGDEST spells the target directory (DSM's
// /var/packages/<pkg>/target is a link to the volume), so that a status call
// with the other spelling neither reports it stopped nor starts a second one.
func TestSPKStatusAnySpelling(t *testing.T) {
	needShell(t, "nohup", "du", "tr", "cut", "tail")
	dest, v := t.TempDir(), t.TempDir()
	writeExecutable(t, filepath.Join(dest, "bin", "ovp-agent"), fakeAgent)
	link := filepath.Join(t.TempDir(), "target")
	if err := os.Symlink(dest, link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v, "config.yaml"), []byte("hub: \"https://mon.example.com\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(d string) []string { return []string{"SYNOPKG_PKGDEST=" + d, "SYNOPKG_PKGVAR=" + v} }
	script := spkDir + "/scripts/start-stop-status"
	if out, err := runScript(t, env(link), script, "start"); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	t.Cleanup(func() { runScript(t, env(dest), script, "stop") })
	pid, _ := os.ReadFile(filepath.Join(v, "ovp-agent.pid"))
	for _, d := range []string{dest, link, dest + "/../" + filepath.Base(dest)} {
		if _, err := runScript(t, env(d), script, "status"); err != nil {
			t.Errorf("status with SYNOPKG_PKGDEST=%s: %v, want exit 0", d, err)
		}
	}
	if out, err := runScript(t, env(dest), script, "start"); err != nil {
		t.Errorf("start again: %v\n%s", err, out)
	}
	if again, _ := os.ReadFile(filepath.Join(v, "ovp-agent.pid")); string(again) != string(pid) {
		t.Errorf("a start with the other spelling started a second agent (pid %q, then %q)", pid, again)
	}
	// Another package's binary of the same name is not this agent.
	other := t.TempDir()
	writeExecutable(t, filepath.Join(other, "bin", "ovp-agent"), fakeAgent)
	if _, err := runScript(t, env(other), script, "status"); err == nil {
		t.Error("status with another package's directory reports the agent as running")
	}
	if out, err := runScript(t, env(dest), script, "stop"); err != nil {
		t.Fatalf("stop: %v\n%s", err, out)
	}
	if _, err := runScript(t, env(link), script, "status"); err == nil {
		t.Error("status after stop: exit 0")
	}
}

// TestSPKStalePidFile checks that a pid file that names another process, or
// holds something that is not a process ID, is never acted on: "kill -TERM
// -1" would end every process of the package user.
func TestSPKStalePidFile(t *testing.T) {
	needShell(t, "sleep", "tr")
	dest, v := t.TempDir(), t.TempDir()
	writeExecutable(t, filepath.Join(dest, "bin", "ovp-agent"), fakeAgent)
	env := []string{"SYNOPKG_PKGDEST=" + dest, "SYNOPKG_PKGVAR=" + v}
	script := spkDir + "/scripts/start-stop-status"

	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	for _, content := range []string{strconv.Itoa(other.Process.Pid), "-1", "", "1 2"} {
		if err := os.WriteFile(filepath.Join(v, "ovp-agent.pid"), []byte(content+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := runScript(t, env, script, "status")
		if ee, ok := err.(interface{ ExitCode() int }); !ok || ee.ExitCode() != 3 {
			t.Errorf("pid file %q: status %v, want exit status 3", content, err)
		}
		if out, err := runScript(t, env, script, "stop"); err != nil {
			t.Errorf("pid file %q: stop: %v\n%s", content, err, out)
		}
	}
	if other.ProcessState != nil || other.Process.Signal(syscall.Signal(0)) != nil {
		t.Error("stop signalled a process that is not the agent")
	}
}

func TestSPKPostuninstDeletesOnlyWhenAsked(t *testing.T) {
	needShell(t, "find")
	v := t.TempDir()
	cfg := filepath.Join(v, "config.yaml")
	writeExecutable(t, cfg, "hub: \"x\"\n")
	writeExecutable(t, filepath.Join(v, "state", "state.json"), "{}")
	for _, env := range [][]string{
		{"SYNOPKG_PKGVAR=" + v, "SYNOPKG_PKG_STATUS=UNINSTALL"},
		{"SYNOPKG_PKGVAR=" + v, "SYNOPKG_PKG_STATUS=UNINSTALL", "wizard_delete_data=false", "wizard_keep_data=true"},
		// An upgrade runs the old package's postuninst without a wizard.
		{"SYNOPKG_PKGVAR=" + v, "SYNOPKG_PKG_STATUS=UPGRADE", "wizard_delete_data=true"},
	} {
		if out, err := runScript(t, env, spkDir+"/scripts/postuninst"); err != nil {
			t.Fatalf("%v: %v\n%s", env, err, out)
		}
		if _, err := os.Stat(cfg); err != nil {
			t.Errorf("postuninst %v removed the settings: %v", env, err)
		}
	}
	if out, err := runScript(t, []string{"SYNOPKG_PKGVAR=" + v, "SYNOPKG_PKG_STATUS=UNINSTALL", "wizard_delete_data=true"}, spkDir+"/scripts/postuninst"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	entries, err := os.ReadDir(v)
	if err != nil || len(entries) != 0 {
		t.Errorf("postuninst with wizard_delete_data=true left %v (%v)", entries, err)
	}
	// Never outside a package's var directory.
	for _, bad := range []string{"", "/", "relative/var"} {
		if out, err := runScript(t, []string{"SYNOPKG_PKGVAR=" + bad, "SYNOPKG_PKG_STATUS=UNINSTALL", "wizard_delete_data=true"}, spkDir+"/scripts/postuninst"); err != nil {
			t.Errorf("SYNOPKG_PKGVAR=%q: %v\n%s", bad, err, out)
		}
	}
}

func TestSPKOtherScripts(t *testing.T) {
	needShell(t)
	for _, s := range []string{"preuninst", "preupgrade", "postupgrade"} {
		if out, err := runScript(t, []string{"SYNOPKG_PKGVAR=" + t.TempDir()}, spkDir+"/scripts/"+s); err != nil {
			t.Errorf("%s: %v\n%s", s, err, out)
		}
	}
}
