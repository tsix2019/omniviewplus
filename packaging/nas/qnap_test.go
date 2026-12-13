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
// sourced, with SYS_QPKG_DIR and the CMD_* variables set.
func TestQPKGPackageRoutines(t *testing.T) {
	needShell(t, "cp", "chmod", "mkdir")
	dir := t.TempDir()
	qpkgRoot := filepath.Join(dir, "OmniViewPlusAgent")
	if err := os.MkdirAll(qpkgRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	example := readRepoFile(t, qpkgDir+"/shared/config.yaml.example")
	if err := os.WriteFile(filepath.Join(qpkgRoot, "config.yaml.example"), example, 0o644); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(dir, "qinstall.sh")
	writeExecutable(t, runner, `CMD_CP=cp CMD_CHMOD=chmod CMD_MKDIR=mkdir CMD_RM=rm
SYS_QPKG_DIR=$2
. "$1"
pkg_install
`)
	run := func() {
		t.Helper()
		if out, err := runFile(t, nil, runner, repoPath(qpkgDir+"/package_routines"), qpkgRoot); err != nil {
			t.Fatalf("pkg_install: %v\n%s", err, out)
		}
	}
	run()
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
	run()
	if b, _ := os.ReadFile(config); string(b) != string(mine) {
		t.Errorf("a second pkg_install changed config.yaml to %q", b)
	}
}

// qnapFakeGetcfg answers the two getcfg queries of the service script.
const qnapFakeGetcfg = `#!/bin/sh
case "$2" in
  Install_Path) echo "$FAKE_QPKG_ROOT" ;;
  Enable) echo "$FAKE_QPKG_ENABLE" ;;
esac
`

func TestQPKGServiceScript(t *testing.T) {
	needShell(t, "nohup", "du", "tee", "ln", "grep", "tr", "cut", "sleep")
	dir, qpkgRoot := t.TempDir(), t.TempDir()
	writeExecutable(t, filepath.Join(dir, "getcfg"), qnapFakeGetcfg)
	writeExecutable(t, filepath.Join(qpkgRoot, "ovp-agent"), fakeAgent)
	writeExecutable(t, filepath.Join(qpkgRoot, "web", "index.html"), "<p>help</p>")
	config := filepath.Join(qpkgRoot, "config.yaml")
	if err := os.WriteFile(config, readRepoFile(t, qpkgDir+"/shared/config.yaml.example"), 0o600); err != nil {
		t.Fatal(err)
	}
	links := filepath.Join(dir, "links")
	env := func(enable string) []string {
		return []string{
			"OVP_TEST_GETCFG=" + filepath.Join(dir, "getcfg"), "OVP_TEST_WEB_LINK_DIR=" + links,
			"FAKE_QPKG_ROOT=" + qpkgRoot, "FAKE_QPKG_ENABLE=" + enable,
		}
	}
	script := qpkgDir + "/shared/OmniViewPlusAgent.sh"
	pidFile := filepath.Join(qpkgRoot, "ovp-agent.pid")

	if _, err := runScript(t, env("FALSE"), script, "start"); err == nil {
		t.Error("start succeeded although the app is disabled")
	}

	out, err := runScript(t, env("TRUE"), script, "start")
	if err != nil || !strings.Contains(out, "set hub and a token") {
		t.Errorf("start without settings: %v\n%s", err, out)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Error("the agent was started without settings")
	}
	if target, err := os.Readlink(filepath.Join(links, "OmniViewPlusAgent")); err != nil || target != filepath.Join(qpkgRoot, "web") {
		t.Errorf("help page link = %q, %v; want the web directory only (config.yaml must not be served)", target, err)
	}

	// A hub address with a user name or password is refused without
	// repeating it (P3-r).
	if err := os.WriteFile(config, []byte("hub: \"https://admin:s3cret@mon.example.com\"\nenroll_token: \"ovp_enr_abc\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = runScript(t, env("TRUE"), script, "start")
	if err == nil || !strings.Contains(out, "user name or password") || strings.Contains(out, "s3cret") {
		t.Errorf("start with a user name in hub: %v\n%s", err, out)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Error("the agent was started with a user name in hub")
	}

	if err := os.WriteFile(config, []byte("hub: \"https://mon.example.com\"\nenroll_token: \"ovp_enr_abc\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runScript(t, env("TRUE"), script, "start"); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	t.Cleanup(func() { runScript(t, env("TRUE"), script, "stop") })
	got, err := os.ReadFile(filepath.Join(qpkgRoot, "fake-agent.out"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"args=run --config " + config, "install_type=package", "state_dir=" + filepath.Join(qpkgRoot, "state")} {
		if !strings.Contains(string(got), want+"\n") {
			t.Errorf("the agent was started without %q:\n%s", want, got)
		}
	}
	if log, _ := os.ReadFile(filepath.Join(qpkgRoot, "ovp-agent.log")); strings.Contains(string(log), "ovp_enr_abc") || strings.Contains(string(log), "s3cret") {
		t.Errorf("ovp-agent.log holds a secret:\n%s", log)
	}
	if st, err := os.Stat(filepath.Join(qpkgRoot, "ovp-agent.log")); err != nil || st.Mode().Perm()&0o007 != 0 {
		t.Errorf("ovp-agent.log: %v, %v; want no access for others", st, err)
	}
	if out, err := runScript(t, env("TRUE"), script, "restart"); err != nil {
		t.Errorf("restart: %v\n%s", err, out)
	}
	if out, err := runScript(t, env("TRUE"), script, "stop"); err != nil {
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
		if out, err := runScript(t, env("TRUE"), script, "stop"); err != nil {
			t.Errorf("stop with pid file %q: %v\n%s", content, err, out)
		}
	}
	if other.ProcessState != nil {
		t.Error("stop ended a process that is not the agent")
	}

	if _, err := runScript(t, env("TRUE"), script, "bogus"); err == nil {
		t.Error("an unknown action succeeded")
	}
}

// qnapFakeDocker stands in for docker in build.sh: "build" reads the
// Dockerfile from stdin, "run" plays qbuild and writes one file per
// architecture listing the package tree. Every call is logged.
const qnapFakeDocker = `#!/bin/sh
printf '%s\n' "$*" >>"$FAKE_DOCKER_LOG"
case "$1" in
  build) cat >/dev/null; exit 0 ;;
  run) ;;
  *) exit 2 ;;
esac
src= version= outdir=
while [ $# -gt 0 ]; do
  case "$1" in
    --volume) src=${2%%:/build}; shift ;;
    --build-version) version=$2; shift ;;
    --build-dir) outdir=$2; shift ;;
  esac
  shift
done
[ "$outdir" = /build/out ] || exit 3
mkdir -p "$src/out"
for arch in x86_64 arm_64; do
  (cd "$src" && find . -type f | LC_ALL=C sort && cat qpkg.cfg) >"$src/out/OmniViewPlusAgent_${version}_${arch}.qpkg"
done
`

func TestQPKGBuildScript(t *testing.T) {
	needShell(t, "find", "sort", "id", "mktemp")
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	writeExecutable(t, filepath.Join(bin, "docker"), qnapFakeDocker)
	amd64, arm64 := filepath.Join(dir, "amd64", "ovp-agent"), filepath.Join(dir, "arm64", "ovp-agent")
	writeExecutable(t, amd64, fakeAgent)
	writeExecutable(t, arm64, fakeAgent)
	log := filepath.Join(dir, "docker.log")
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "FAKE_DOCKER_LOG=" + log}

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
	for _, f := range []string{
		"./qpkg.cfg", "./package_routines", "./x86_64/ovp-agent", "./arm_64/ovp-agent",
		"./shared/OmniViewPlusAgent.sh", "./shared/config.yaml.example", "./shared/web/index.html",
		"./shared/LICENSE", "./shared/NOTICE", "./icons/OmniViewPlusAgent.gif",
	} {
		if !strings.Contains(string(b), f+"\n") {
			t.Errorf("the package tree lacks %s:\n%s", f, b)
		}
	}
	calls, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "build ") || !strings.Contains(lines[0], "--tag omniviewplus-qdk:2.5.4") {
		t.Fatalf("docker calls:\n%s", calls)
	}
	for _, w := range []string{"--network none", "--build-version 1.2.3", "omniviewplus-qdk:2.5.4"} {
		if !strings.Contains(lines[1], w) {
			t.Errorf("docker run lacks %q: %s", w, lines[1])
		}
	}
}
