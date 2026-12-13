package nas

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
)

const qpkgDir = "packaging/qnap/qpkg"

func TestQNAPComposeMatchesSynology(t *testing.T) {
	for _, name := range []string{"hub.yaml", "agent.yaml"} {
		q := loadCompose(t, "packaging/qnap/compose/"+name)
		s := loadCompose(t, "packaging/synology/compose/"+name)
		if !reflect.DeepEqual(q.Services, s.Services) || !reflect.DeepEqual(q.Volumes, s.Volumes) || q.Name != s.Name {
			t.Errorf("packaging/qnap/compose/%s differs from the Synology file of the same name (only comments may differ)", name)
		}
	}
	checkSocketOptIn(t, "packaging/qnap/compose/agent.yaml")
	for _, name := range []string{"hub.yaml", "agent.yaml"} {
		text := string(readRepoFile(t, "packaging/qnap/compose/"+name))
		if !strings.Contains(text, "Container Station") || !strings.Contains(text, "/guide/install-qnap") {
			t.Errorf("packaging/qnap/compose/%s does not explain the Container Station steps", name)
		}
		if strings.Contains(text, "Container Manager") || strings.Contains(text, "install-synology") {
			t.Errorf("packaging/qnap/compose/%s still has Synology instructions", name)
		}
	}
}

// qpkgConfig reads the KEY="value" lines of qpkg.cfg.
func qpkgConfig(t *testing.T) map[string]string {
	t.Helper()
	re := regexp.MustCompile(`^([A-Z_]+)="(.*)"$`)
	cfg := map[string]string{}
	for _, line := range strings.Split(string(readRepoFile(t, qpkgDir+"/qpkg.cfg")), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := re.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("qpkg.cfg line %q is not KEY=\"value\"", line)
		}
		cfg[m[1]] = m[2]
	}
	return cfg
}

func TestQPKGConfig(t *testing.T) {
	cfg := qpkgConfig(t)
	for key, want := range map[string]string{
		"QPKG_NAME":            "OmniViewPlusAgent",
		"QPKG_VER":             "0.0.0",
		"QPKG_AUTHOR":          "tsix2019",
		"QPKG_SERVICE_PROGRAM": "OmniViewPlusAgent.sh",
		"QPKG_WEBUI":           "/cgi-bin/qpkg/OmniViewPlusAgent/index.html",
		"QPKG_WEB_PORT":        "-1",
	} {
		if cfg[key] != want {
			t.Errorf("qpkg.cfg %s = %q, want %q", key, cfg[key], want)
		}
	}
	if len(cfg["QPKG_NAME"]) > 20 {
		t.Errorf("QPKG_NAME is longer than 20 characters")
	}
	if _, ok := cfg["QPKG_CONFIG"]; ok {
		t.Error("qpkg.cfg must not list config.yaml in QPKG_CONFIG (upgrades would rename the user's file)")
	}
	for _, f := range []string{
		"shared/" + cfg["QPKG_SERVICE_PROGRAM"],
		"shared/web/index.html",
		"shared/config.yaml.example",
		"icons/" + cfg["QPKG_NAME"] + ".gif",
		"icons/" + cfg["QPKG_NAME"] + "_80.gif",
		"icons/" + cfg["QPKG_NAME"] + "_gray.gif",
	} {
		if _, err := os.Stat(repoPath(qpkgDir + "/" + f)); err != nil {
			t.Errorf("%s/%s: %v", qpkgDir, f, err)
		}
	}
	routines := string(readRepoFile(t, qpkgDir+"/package_routines"))
	for _, want := range []string{"pkg_install(){", `"$SYS_QPKG_DIR/config.yaml.example"`, "PKG_PRE_REMOVE="} {
		if !strings.Contains(routines, want) {
			t.Errorf("package_routines lacks %q", want)
		}
	}
	docker := string(readRepoFile(t, "packaging/qnap/Dockerfile.qdk"))
	for _, want := range []string{"ARG QDK_VERSION=2.5.4", "sha256sum -c", `ENTRYPOINT ["qbuild"]`} {
		if !strings.Contains(docker, want) {
			t.Errorf("Dockerfile.qdk lacks %q", want)
		}
	}
	// The base image is pinned by digest, not only by tag.
	if !regexp.MustCompile(`(?m)^FROM ubuntu:24\.04@sha256:[0-9a-f]{64}$`).MatchString(docker) {
		t.Error("Dockerfile.qdk: FROM must pin ubuntu:24.04 by digest")
	}
}

// TestQPKGTexts checks the wording a user sees: the panel gives a device
// token under Add device and an enrollment token under New enrollment token
// (preflight A11).
func TestQPKGTexts(t *testing.T) {
	for _, rel := range []string{qpkgDir + "/shared/config.yaml.example", qpkgDir + "/shared/web/index.html", "packaging/qnap/compose/agent.yaml"} {
		text := string(readRepoFile(t, rel))
		if strings.Contains(text, "shows both") || strings.Contains(text, "creates an enrollment token") || strings.Contains(text, "and create an enrollment token") {
			t.Errorf("%s says Add device creates an enrollment token; it gives a device token", rel)
		}
		if strings.Contains(text, "Add device") && !strings.Contains(text, "New enrollment token") {
			t.Errorf("%s mentions Add device but not New enrollment token", rel)
		}
		if strings.Contains(text, "privileged") && !strings.Contains(text, "not privileged") {
			t.Errorf("%s: the container is not privileged (P3-g)", rel)
		}
	}
	html := string(readRepoFile(t, qpkgDir+"/shared/web/index.html"))
	for _, want := range []string{"添加设备", "新建注册令牌", "install-qnap", "root"} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
}

func TestQPKGConfigExample(t *testing.T) {
	b := readRepoFile(t, qpkgDir+"/shared/config.yaml.example")
	// The agent's own strict loader accepts the file: every key is one of
	// its keys. With hub empty, Validate then refuses it.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load([]string{"--config", path}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("the agent cannot load config.yaml.example: %v", err)
	}
	if cfg.Hub != "" || cfg.Token != "" || cfg.EnrollToken != "" || cfg.Name != "" {
		t.Errorf("config.yaml.example sets values: hub %q, token %q, enroll_token %q, name %q", cfg.Hub, cfg.Token, cfg.EnrollToken, cfg.Name)
	}
	var keys []string
	for _, line := range strings.Split(string(b), "\n") {
		if k, _, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, "#") && line != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	if want := []string{"enroll_token", "hub", "name", "token"}; !slices.Equal(keys, want) {
		t.Errorf("config.yaml.example keys %v, want %v", keys, want)
	}
	// The service script recognises an unconfigured agent by this line.
	if !strings.Contains(string(b), "\nhub: \"\"\n") {
		t.Error(`config.yaml.example lacks the line hub: ""`)
	}
}

// TestQPKGPackageRoutines runs pkg_install the way QDK's qinstall.sh does:
// sourced, with SYS_QPKG_DIR and the CMD_* variables set. The package tree
// arrives with the build user's IDs and loose modes; pkg_install must give
// all of it to root and remove group and other write permission without
// following links (decision P3-x). As root (the Docker run) the real chown
// is used and the owners are checked; otherwise a fake chown records its
// arguments.
func TestQPKGPackageRoutines(t *testing.T) {
	needShell(t, "cp", "chmod", "mkdir", "find", "chown")
	dir := t.TempDir()
	qpkgRoot := filepath.Join(dir, "OmniViewPlusAgent")
	example := readRepoFile(t, qpkgDir+"/shared/config.yaml.example")
	files := map[string]os.FileMode{
		"config.yaml.example":  0o666,
		"ovp-agent":            0o777,
		"OmniViewPlusAgent.sh": 0o775,
		"web/index.html":       0o664,
	}
	for name, mode := range files {
		writeExecutable(t, filepath.Join(qpkgRoot, name), string(example))
		if err := os.Chmod(filepath.Join(qpkgRoot, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{qpkgRoot, filepath.Join(qpkgRoot, "web")} {
		if err := os.Chmod(d, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	// A link in the tree to a file outside it: neither its owner nor its
	// mode may change.
	outside := filepath.Join(dir, "outside")
	if err := os.WriteFile(outside, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outside, 0o666); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(qpkgRoot, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	isRoot := os.Geteuid() == 0
	chown, log := "chown", filepath.Join(dir, "chown.log")
	if isRoot {
		for _, p := range []string{qpkgRoot, outside, link, filepath.Join(qpkgRoot, "web"), filepath.Join(qpkgRoot, "web/index.html"), filepath.Join(qpkgRoot, "ovp-agent")} {
			if err := os.Lchown(p, 1001, 1001); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		chown = filepath.Join(dir, "fake-chown")
		writeExecutable(t, chown, "#!/bin/sh\nprintf '%s\\n' \"$*\" >>\""+log+"\"\n")
	}
	runner := filepath.Join(dir, "qinstall.sh")
	writeExecutable(t, runner, `CMD_CP=cp CMD_CHMOD=chmod CMD_MKDIR=mkdir CMD_RM=rm CMD_CHOWN=$3
SYS_QPKG_DIR=$2
. "$1"
pkg_install
`)
	run := func() {
		t.Helper()
		if out, err := runFile(t, nil, runner, repoPath(qpkgDir+"/package_routines"), qpkgRoot, chown); err != nil {
			t.Fatalf("pkg_install: %v\n%s", err, out)
		}
	}
	run()

	err := filepath.WalkDir(qpkgRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink == 0 && st.Mode().Perm()&0o022 != 0 {
			t.Errorf("%s: mode %v is writable by group or others", p, st.Mode().Perm())
		}
		if isRoot {
			if uid, gid, ok := qnapOwner(p); !ok || uid != 0 || gid != 0 {
				t.Errorf("%s: owner %d:%d, want 0:0", p, uid, gid)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(outside); st.Mode().Perm() != 0o666 {
		t.Errorf("the file outside the tree changed mode to %v (a link was followed)", st.Mode().Perm())
	}
	if isRoot {
		if uid, _, _ := qnapOwner(outside); uid != 1001 {
			t.Errorf("the file outside the tree changed owner to %d (a link was followed)", uid)
		}
	} else {
		b, _ := os.ReadFile(log)
		calls := string(b)
		for _, want := range []string{qpkgRoot, link, filepath.Join(qpkgRoot, "ovp-agent"), filepath.Join(qpkgRoot, "web/index.html")} {
			if !strings.Contains(calls, " "+want+" ") && !strings.Contains(calls, " "+want+"\n") {
				t.Errorf("chown was not called for %s:\n%s", want, calls)
			}
		}
		for _, line := range strings.Split(strings.TrimSpace(calls), "\n") {
			if !strings.HasPrefix(line, "-h 0:0 ") {
				t.Errorf("chown called as %q, want -h 0:0 ...", line)
			}
		}
		if strings.Contains(calls, outside) {
			t.Errorf("chown was called for the link target:\n%s", calls)
		}
	}

	checkMarker := func() {
		t.Helper()
		marker := filepath.Join(qpkgRoot, ".install-type")
		st, err := os.Lstat(marker)
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0o644 {
			t.Fatalf(".install-type: %v, %v; want a regular 0644 file (decision P3-ac)", st, err)
		}
		if b, _ := os.ReadFile(marker); string(b) != "package\n" {
			t.Errorf(".install-type = %q, want \"package\\n\"", b)
		}
	}
	checkMarker()

	config := filepath.Join(qpkgRoot, "config.yaml")
	b, err := os.ReadFile(config)
	if err != nil || string(b) != string(example) {
		t.Fatalf("config.yaml = %q, %v; want a copy of the example", b, err)
	}
	if st, _ := os.Stat(config); st.Mode().Perm() != 0o600 {
		t.Errorf("config.yaml mode = %v, want 0600", st.Mode().Perm())
	}
	if st, err := os.Stat(filepath.Join(qpkgRoot, "state")); err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Errorf("state: %v, %v; want a 0700 directory", st, err)
	}
	// An upgrade keeps the user's settings.
	mine := []byte("hub: \"https://mon.example.com\"\n")
	if err := os.WriteFile(config, mine, 0o600); err != nil {
		t.Fatal(err)
	}
	// A link in place of the marker is replaced, never written through.
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(qpkgRoot, ".install-type")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(qpkgRoot, ".install-type")); err != nil {
		t.Fatal(err)
	}
	run()
	if b, _ := os.ReadFile(config); string(b) != string(mine) {
		t.Errorf("a second pkg_install changed config.yaml to %q", b)
	}
	checkMarker()
	if b, _ := os.ReadFile(victim); string(b) != "keep\n" {
		t.Errorf("pkg_install wrote the marker through a link: %q", b)
	}
}

// qnapFakeGetcfg answers the two getcfg queries of the service script.
const qnapFakeGetcfg = `#!/bin/sh
case "$2" in
  Install_Path) echo "$FAKE_QPKG_ROOT" ;;
  Enable) echo "$FAKE_QPKG_ENABLE" ;;
esac
`

// The lines of the service script that its tests replace. The installed
// script has no test hooks: it runs as root.
var qpkgScriptFixed = []string{"GETCFG=/sbin/getcfg\n", "WEB_LINK_DIR=/home/httpd/cgi-bin/qpkg\n", "ROOT_UID=0\n"}

func TestQPKGServiceScriptHasNoTestHooks(t *testing.T) {
	text := string(readRepoFile(t, qpkgDir+"/shared/OmniViewPlusAgent.sh"))
	for _, line := range qpkgScriptFixed {
		if strings.Count(text, line) != 1 {
			t.Errorf("OmniViewPlusAgent.sh must contain the line %q exactly once", strings.TrimSpace(line))
		}
	}
	if strings.Contains(text, "OVP_TEST") {
		t.Error("OmniViewPlusAgent.sh runs as root and must not read test hooks from the environment")
	}
}

// qpkgService is a copy of the service script in which the getcfg command,
// the web link directory and the expected owner are replaced, and the
// environment to run it with.
type qpkgService struct {
	script, root, config, links, getcfg string
}

func newQPKGService(t *testing.T) *qpkgService {
	t.Helper()
	dir, root := t.TempDir(), t.TempDir()
	s := &qpkgService{root: root, config: filepath.Join(root, "config.yaml"), links: filepath.Join(dir, "links"), getcfg: filepath.Join(dir, "getcfg")}
	writeExecutable(t, s.getcfg, qnapFakeGetcfg)
	writeExecutable(t, filepath.Join(root, "ovp-agent"), fakeAgent)
	writeExecutable(t, filepath.Join(root, "web", "index.html"), "<p>help</p>")
	for _, p := range []string{filepath.Join(root, "web", "index.html"), root, filepath.Join(root, "web")} {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(s.config, readRepoFile(t, qpkgDir+"/shared/config.yaml.example"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := string(readRepoFile(t, qpkgDir+"/shared/OmniViewPlusAgent.sh"))
	for i, v := range []string{s.getcfg, s.links, strconv.Itoa(os.Geteuid())} {
		line := qpkgScriptFixed[i]
		if strings.Count(text, line) != 1 {
			t.Fatalf("OmniViewPlusAgent.sh lacks the line %q", strings.TrimSpace(line))
		}
		name, _, _ := strings.Cut(line, "=")
		text = strings.Replace(text, line, name+"='"+v+"'\n", 1)
	}
	s.script = filepath.Join(dir, "OmniViewPlusAgent.sh")
	writeExecutable(t, s.script, text)
	return s
}

func (s *qpkgService) run(t *testing.T, enable string, args ...string) (string, error) {
	t.Helper()
	return runFile(t, []string{"FAKE_QPKG_ROOT=" + s.root, "FAKE_QPKG_ENABLE=" + enable}, s.script, args...)
}

func (s *qpkgService) setConfig(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(s.config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestQPKGServiceScript(t *testing.T) {
	needShell(t, "nohup", "du", "tee", "ln", "sed", "head", "tr", "cut", "find", "sleep")
	s := newQPKGService(t)
	pidFile := filepath.Join(s.root, "ovp-agent.pid")

	if _, err := s.run(t, "FALSE", "start"); err == nil {
		t.Error("start succeeded although the app is disabled")
	}

	out, err := s.run(t, "TRUE", "start")
	if err != nil || !strings.Contains(out, "set hub and a token") {
		t.Errorf("start without settings: %v\n%s", err, out)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Error("the agent was started without settings")
	}
	if target, err := os.Readlink(filepath.Join(s.links, "OmniViewPlusAgent")); err != nil || target != filepath.Join(s.root, "web") {
		t.Errorf("help page link = %q, %v; want the web directory only (config.yaml must not be served)", target, err)
	}
	for _, unset := range []string{"hub: ''\n", "hub:\n", "hub: \"\"  # set me@example.com\n", "token: \"x\"\n"} {
		s.setConfig(t, unset)
		if out, err := s.run(t, "TRUE", "start"); err != nil || !strings.Contains(out, "set hub and a token") {
			t.Errorf("start with %q: %v\n%s", unset, err, out)
		}
	}

	// A hub address with a user name or password is refused without
	// repeating it (P3-r), whatever the quoting.
	for _, bad := range []string{
		"hub: \"https://admin:s3cret@mon.example.com\"\n",
		"hub: 'https://admin:s3cret@mon.example.com'  # x\n",
		"hub: https://admin:s3cret@mon.example.com\n",
	} {
		s.setConfig(t, bad+"enroll_token: \"ovp_enr_abc\"\n")
		out, err := s.run(t, "TRUE", "start")
		if err == nil || !strings.Contains(out, "user name or password") || strings.Contains(out, "s3cret") {
			t.Errorf("start with %q: %v\n%s", bad, err, out)
		}
		if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
			t.Errorf("the agent was started with %q", bad)
		}
	}

	// An "@" in a comment after the address is not part of it.
	s.setConfig(t, "hub: \"https://mon.example.com\"  # ask admin@example.com\nenroll_token: \"ovp_enr_abc\"\n")
	if out, err := s.run(t, "TRUE", "start"); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	t.Cleanup(func() { s.run(t, "TRUE", "stop") })
	got, err := os.ReadFile(filepath.Join(s.root, "fake-agent.out"))
	if err != nil {
		t.Fatal(err)
	}
	// Relative to the checked install directory, the agent's working
	// directory (no path lookup between the check and the exec).
	for _, want := range []string{"args=run --config ./config.yaml", "install_type=package", "state_dir=./state"} {
		if !strings.Contains(string(got), want+"\n") {
			t.Errorf("the agent was started without %q:\n%s", want, got)
		}
	}
	if log, _ := os.ReadFile(filepath.Join(s.root, "ovp-agent.log")); strings.Contains(string(log), "ovp_enr_abc") || strings.Contains(string(log), "s3cret") {
		t.Errorf("ovp-agent.log holds a secret:\n%s", log)
	}
	if st, err := os.Stat(filepath.Join(s.root, "ovp-agent.log")); err != nil || st.Mode().Perm()&0o007 != 0 {
		t.Errorf("ovp-agent.log: %v, %v; want no access for others", st, err)
	}
	if out, err := s.run(t, "TRUE", "restart"); err != nil {
		t.Errorf("restart: %v\n%s", err, out)
	}
	if out, err := s.run(t, "TRUE", "stop"); err != nil {
		t.Fatalf("stop: %v\n%s", err, out)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Error("stop left the pid file")
	}

	// A pid file that names another process is never acted on.
	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	for _, content := range []string{"-1", strconv.Itoa(other.Process.Pid)} {
		if err := os.WriteFile(pidFile, []byte(content+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := s.run(t, "TRUE", "stop"); err != nil {
			t.Errorf("stop with pid file %q: %v\n%s", content, err, out)
		}
	}
	if other.ProcessState != nil {
		t.Error("stop ended a process that is not the agent")
	}

	if _, err := s.run(t, "TRUE", "bogus"); err == nil {
		t.Error("an unknown action succeeded")
	}
}

// TestQPKGServiceScriptRefusesForeignFiles checks decision P3-x: the agent
// runs as root, so the script starts nothing, and links nothing, unless the
// install directory and everything in it belong to root (here: the user
// running the test) and are not writable by group or others, and the
// directory and the binary are no symbolic links. The foreign-owner case
// needs real root and runs in the Docker run.
func TestQPKGServiceScriptRefusesForeignFiles(t *testing.T) {
	needShell(t, "find", "sed", "head", "ln", "tee")
	for _, tc := range []struct {
		name   string
		root   bool
		breaks func(t *testing.T, s *qpkgService)
	}{
		{"group-writable directory", false, func(t *testing.T, s *qpkgService) { chmod(t, s.root, 0o775) }},
		{"other-writable binary", false, func(t *testing.T, s *qpkgService) { chmod(t, filepath.Join(s.root, "ovp-agent"), 0o757) }},
		{"group-writable help page", false, func(t *testing.T, s *qpkgService) { chmod(t, filepath.Join(s.root, "web", "index.html"), 0o664) }},
		{"binary is a link", false, func(t *testing.T, s *qpkgService) {
			target := filepath.Join(t.TempDir(), "ovp-agent")
			writeExecutable(t, target, fakeAgent)
			bin := filepath.Join(s.root, "ovp-agent")
			if err := os.Remove(bin); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, bin); err != nil {
				t.Fatal(err)
			}
		}},
		{"install directory is a link", false, func(t *testing.T, s *qpkgService) {
			link := filepath.Join(t.TempDir(), "OmniViewPlusAgent")
			if err := os.Symlink(s.root, link); err != nil {
				t.Fatal(err)
			}
			s.root = link
		}},
		{"binary owned by another user", true, func(t *testing.T, s *qpkgService) {
			if err := os.Lchown(filepath.Join(s.root, "ovp-agent"), 1001, 1001); err != nil {
				t.Fatal(err)
			}
		}},
		{"file in the directory owned by another user", true, func(t *testing.T, s *qpkgService) {
			if err := os.Lchown(filepath.Join(s.root, "web"), 1001, 1001); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.root && os.Geteuid() != 0 {
				t.Skip("needs root to give a file to another user; the ci.yml root-only QPKG step runs it")
			}
			s := newQPKGService(t)
			s.setConfig(t, "hub: \"https://mon.example.com\"\nenroll_token: \"ovp_enr_abc\"\n")
			tc.breaks(t, s)
			out, err := s.run(t, "TRUE", "start")
			if err == nil || !strings.Contains(out, "not starting") || !strings.Contains(out, "P3-x") {
				t.Errorf("start: %v\n%s", err, out)
			}
			if _, err := os.Lstat(filepath.Join(s.links, "OmniViewPlusAgent")); !os.IsNotExist(err) {
				t.Error("the help page was linked anyway")
			}
			for _, f := range []string{"ovp-agent.pid", "fake-agent.out", "ovp-agent.log"} {
				if _, err := os.Lstat(filepath.Join(s.root, f)); !os.IsNotExist(err) {
					t.Errorf("%s exists: the script went on", f)
				}
			}
		})
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// qnapFakeDocker stands in for docker in build.sh: "build" reads the
// Dockerfile from stdin; "run" runs the container's shell script on the
// host with the package tree in place of /build, and with qbuild and (when
// not root) chown taken from FAKE_BIN. Run as root, it first gives the tree
// to user 1001, as a bind mount from a CI runner would show it. Every call
// is logged.
const qnapFakeDocker = `#!/bin/sh
printf '%s\n' "$*" | tr '\n' ' ' >>"$FAKE_DOCKER_LOG"
echo >>"$FAKE_DOCKER_LOG"
case "$1" in
  build) cat >/dev/null; exit 0 ;;
  run) shift ;;
  *) exit 2 ;;
esac
src=
while [ $# -gt 0 ]; do
  case "$1" in
    --volume) src=${2%:/build}; shift 2 ;;
    --network | --workdir | --entrypoint | --cap-drop | --cap-add | --security-opt) shift 2 ;;
    -c) break ;;
    *) shift ;;
  esac
done
[ "$1" = -c ] && [ "$7" = /build ] || exit 3
if [ "$(id -u)" = 0 ]; then chown -R -h 1001:1001 "$src"; fi
PATH="$FAKE_BIN:$PATH" exec sh -c "$2" "$3" "$4" "$5" "$6" "$src"
`

// qnapFakeQbuild writes one file per architecture listing the owner, mtime
// and path of every file of the package tree, then qpkg.cfg.
const qnapFakeQbuild = `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    --build-version) v=$2; shift 2 ;;
    --build-dir) out=$2; shift 2 ;;
    *) exit 4 ;;
  esac
done
tree=$(dirname "$out")
mkdir -p "$out"
for arch in x86_64 arm_64; do
  (cd "$tree" && find . -path ./out -prune -o -printf '%U:%G %T@ %p\n' | LC_ALL=C sort && echo --- && cat qpkg.cfg) >"$out/OmniViewPlusAgent_${v}_${arch}.qpkg"
done
`

func TestQPKGBuildScript(t *testing.T) {
	needShell(t, "find", "sort", "id", "mktemp", "touch", "chown")
	dir := t.TempDir()
	bin, fake := filepath.Join(dir, "bin"), filepath.Join(dir, "fake")
	writeExecutable(t, filepath.Join(bin, "docker"), qnapFakeDocker)
	writeExecutable(t, filepath.Join(fake, "qbuild"), qnapFakeQbuild)
	isRoot := os.Geteuid() == 0
	log := filepath.Join(dir, "docker.log")
	if !isRoot {
		writeExecutable(t, filepath.Join(fake, "chown"), "#!/bin/sh\nprintf 'chown %s\\n' \"$*\" >>\"$FAKE_DOCKER_LOG\"\n")
	}
	amd64, arm64 := filepath.Join(dir, "amd64", "ovp-agent"), filepath.Join(dir, "arm64", "ovp-agent")
	writeExecutable(t, amd64, fakeAgent)
	writeExecutable(t, arm64, fakeAgent)
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "FAKE_BIN=" + fake, "FAKE_DOCKER_LOG=" + log, "SOURCE_DATE_EPOCH=1700000000"}

	for _, args := range [][]string{
		{"1.2", amd64, arm64, dir},
		{"0.5.0-rc.1", amd64, arm64, dir},
		{"1234.5678.9", amd64, arm64, dir}, // QPKG_VER holds at most 10 characters
		{"1.2.3", filepath.Join(dir, "missing"), arm64, dir},
		{"1.2.3", amd64, arm64},
	} {
		out, err := runScript(t, env, "packaging/qnap/build.sh", args...)
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 2 {
			t.Errorf("build.sh %v: %v, want exit status 2:\n%s", args, err, out)
		}
	}
	if out, err := runScript(t, with(env, "SOURCE_DATE_EPOCH=yesterday"), "packaging/qnap/build.sh", "1.2.3", amd64, arm64, dir); err == nil {
		t.Errorf("build.sh accepted SOURCE_DATE_EPOCH=yesterday:\n%s", out)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Error("build.sh ran docker although the arguments were wrong")
	}

	out, err := runScript(t, env, "packaging/qnap/build.sh", "1.2.3", amd64, arm64, filepath.Join(dir, "out"))
	if err != nil {
		t.Fatalf("build.sh: %v\n%s", err, out)
	}
	var want []string
	for _, arch := range []string{"x86_64", "arm_64"} {
		want = append(want, filepath.Join(dir, "out", "omniviewplus-agent_1.2.3_qnap_"+arch+".qpkg"))
	}
	if got := strings.Fields(out); !slices.Equal(got, want) {
		t.Errorf("build.sh printed %q, want %q", got, want)
	}
	b, err := os.ReadFile(want[0])
	if err != nil {
		t.Fatal(err)
	}
	listing, cfg, _ := strings.Cut(string(b), "---\n")
	var paths []string
	for _, line := range strings.Split(strings.TrimSpace(listing), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			t.Fatalf("listing line %q", line)
		}
		paths = append(paths, f[2])
		// "." is where qbuild writes out/, so its time changes.
		if f[2] != "." && !strings.HasPrefix(f[1], "1700000000.") {
			t.Errorf("%s: mtime %s, want SOURCE_DATE_EPOCH", f[2], f[1])
		}
		if isRoot && f[0] != "0:0" {
			t.Errorf("%s: owner %s when qbuild ran, want 0:0 (decision P3-x)", f[2], f[0])
		}
	}
	for _, f := range []string{
		"./qpkg.cfg", "./package_routines", "./x86_64/ovp-agent", "./arm_64/ovp-agent",
		"./shared/OmniViewPlusAgent.sh", "./shared/config.yaml.example", "./shared/web/index.html",
		"./shared/LICENSE", "./shared/NOTICE", "./icons/OmniViewPlusAgent.gif",
	} {
		if !slices.Contains(paths, f) {
			t.Errorf("the package tree lacks %s:\n%s", f, listing)
		}
	}
	if !strings.Contains(cfg, `QPKG_NAME="OmniViewPlusAgent"`) {
		t.Errorf("qpkg.cfg missing from the package:\n%s", cfg)
	}

	calls, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "build ") || !strings.Contains(lines[0], "--tag omniviewplus-qdk:2.5.4") {
		t.Fatalf("docker calls:\n%s", calls)
	}
	for _, w := range []string{
		"run --rm --network none", "--entrypoint /bin/sh omniviewplus-qdk:2.5.4", " sh 1700000000 1.2.3 ", "TAR_OPTIONS=",
		"--cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --cap-add FOWNER --security-opt no-new-privileges",
	} {
		if !strings.Contains(lines[1], w) {
			t.Errorf("docker run lacks %q: %s", w, lines[1])
		}
	}
	if strings.Contains(lines[1], "--user") {
		t.Errorf("qbuild must run as root in the container (decision P3-x): %s", lines[1])
	}
	if !isRoot {
		me := strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
		rest := strings.Join(lines[2:], "\n")
		for _, w := range []string{"chown -R -h 0:0 ", "chown -R -h " + me + " "} {
			if !strings.Contains(rest, w) {
				t.Errorf("the container script did not run %q:\n%s", w, rest)
			}
		}
	}
}
