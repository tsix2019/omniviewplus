package installer

import (
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// The OpenWrt tests run install.sh against a fake router: OVP_TEST_ROOT (with
// OVP_INSTALL_DIR) puts every system path below a temporary directory, and
// fake opkg, apk and uci commands come first on PATH. Every fake command and
// init script logs its arguments to $OVP_FAKE_CMDS, one call per line, and
// its whole environment to $OVP_FAKE_ENV; uci also logs what "uci batch"
// reads on stdin to $OVP_FAKE_UCI. The tokens may only ever appear there
// (C2, C14).

// fakePkgFns are the parts of the fake package managers that install and
// remove the fake packages: a file per package below .pkg, and for
// omniviewplus-agent what the real package installs.
const fakePkgFns = `R=$OVP_TEST_ROOT
log_call() {
  printf '%s\n' "$*" >>"$OVP_FAKE_CMDS"
  { printf '== %s\n' "$*"; env; } >>"$OVP_FAKE_ENV"
}
# OVP_FAKE_PM_FAIL makes installing that package fail before anything is
# written, OVP_FAKE_PM_PARTIAL after the agent's files are in place, and
# OVP_FAKE_SIM_FAIL makes the dry run (--noaction, -s) fail for it.
sim() {
  if [ -n "${OVP_FAKE_SIM_NOSPACE:-}" ]; then
    echo " * verify_pkg_installable: Only have 1024kb available on filesystem /overlay, pkg omniviewplus-agent needs 11264"
    exit 1
  fi
  for p in "$@"; do
    [ "$p" != "${OVP_FAKE_SIM_FAIL:-}" ] || exit 1
  done
  exit 0
}
pkg_add() {
  [ "$1" != "${OVP_FAKE_PM_FAIL:-}" ] || exit 1
  mkdir -p "$R/.pkg" && : >"$R/.pkg/$1"
  if [ "$1" = omniviewplus-agent ]; then
    mkdir -p "$R/usr/bin" "$R/usr/share/ovp-agent" "$R/etc/init.d" "$R/etc/config" "$R/etc/omniviewplus"
    echo pkg-binary >"$R/usr/bin/ovp-agent"
    echo package >"$R/usr/share/ovp-agent/install-type"
    cp "$OVP_FAKE_BIN/omniviewplus.init" "$R/etc/init.d/omniviewplus"
    if [ ! -f "$R/etc/config/omniviewplus" ]; then
      printf "config agent 'main'\n" >"$R/etc/config/omniviewplus"
      chmod 644 "$R/etc/config/omniviewplus"
    fi
  fi
  [ "$1" != "${OVP_FAKE_PM_PARTIAL:-}" ] || exit 1
}
# Like opkg and apk, removal keeps the modified configuration file.
pkg_del() {
  rm -f "$R/.pkg/$1"
  if [ "$1" = omniviewplus-agent ]; then
    rm -f "$R/usr/bin/ovp-agent" "$R/usr/share/ovp-agent/install-type" "$R/etc/init.d/omniviewplus"
  fi
}
`

const (
	fakeOpkgSh = "#!/bin/sh\n" + fakePkgFns + `log_call opkg "$@"
# OVP_FAKE_PM_KILL: a signal reaches install.sh while this step runs.
if [ "$1" = "${OVP_FAKE_PM_KILL:-}" ]; then kill -TERM $PPID; sleep 1; fi
case "$1" in
  update) ;;
  install)
    shift
    [ "$1" != --noaction ] || { shift; sim "$@"; }
    for p in "$@"; do pkg_add "$p"; done
    ;;
  remove)
    # Like opkg, a package another installed package depends on is not
    # removed: omniviewplus-agent-clients depends on omniviewplus-agent.
    if [ "$2" = omniviewplus-agent ] && [ -f "$R/.pkg/omniviewplus-agent-clients" ]; then
      echo " * print_dependents_warning: Package omniviewplus-agent is depended upon by packages:" >&2
      exit 255
    fi
    pkg_del "$2"
    ;;
  list-installed) [ ! -f "$R/.pkg/$2" ] || echo "$2 - 9.9.9-r1" ;;
  *) exit 1 ;;
esac
exit 0
`
	fakeApkSh = "#!/bin/sh\n" + fakePkgFns + `log_call apk "$@"
case "$1" in
  --print-arch) echo "$OVP_FAKE_ARCH" ;;
  update) ;;
  add)
    shift
    [ "$1" != -s ] || { shift; sim "$@"; }
    for p in "$@"; do pkg_add "$p"; done
    ;;
  del)
    # Like apk, a package another installed package depends on stays
    # installed: it only leaves the world file, and apk del succeeds.
    if [ "$2" = omniviewplus-agent ] && [ -f "$R/.pkg/omniviewplus-agent-clients" ]; then
      exit 0
    fi
    pkg_del "$2"
    ;;
  info) [ "$2" = -e ] && [ -f "$R/.pkg/$3" ] || exit 1 ;;
  *) exit 1 ;;
esac
exit 0
`
	// "uci batch" keeps the options it sets in the configuration file, one
	// "<option>=<value>" line each after the header the fake package writes,
	// and "delete" drops them: like the real uci, what a run stored is there
	// for the next run, until --purge removes the file. "get" answers from
	// there.
	fakeUciSh = `#!/bin/sh
printf 'uci %s\n' "$*" >>"$OVP_FAKE_CMDS"
{ printf '== uci %s\n' "$*"; env; } >>"$OVP_FAKE_ENV"
while [ $# -gt 0 ]; do
  case "$1" in
    -q) shift ;;
    -c) shift 2 ;;
    *) break ;;
  esac
done
conf="$OVP_TEST_ROOT/etc/config/omniviewplus"
# drop OPTION: removes OPTION's line; "cat >" keeps the file's mode.
drop() {
  awk -v k="$1=" 'index($0, k) != 1' "$conf" >"$conf.t" && cat "$conf.t" >"$conf" && rm -f "$conf.t"
}
case "$1" in
  batch)
    in=$(cat)
    { echo "== batch $(ls -l "$conf" | cut -c1-10)"; printf '%s\n' "$in"; } >>"$OVP_FAKE_UCI"
    printf '%s\n' "$in" | while IFS= read -r l; do
      case "$l" in
        'set '*=*)
          k=${l#set }
          drop "${k%%=*}"
          printf '%s\n' "$k" >>"$conf"
          ;;
        'delete '*) drop "${l#delete }" ;;
      esac
    done
    ;;
  get)
    [ -f "$conf" ] || exit 1
    v=$(awk -v k="$2=" 'index($0, k) == 1 { v = substr($0, length(k) + 1) } END { print v }' "$conf")
    [ -n "$v" ] || exit 1
    printf '%s\n' "$v" | sed "s/^'//; s/'\$//; s/'\\\\''/'/g"
    ;;
  *) exit 1 ;;
esac
`
)

// fakeInit returns an init script that logs its calls as "<name> <args>".
func fakeInit(name string) string {
	return `#!/bin/sh
printf '` + name + ` %s\n' "$*" >>"$OVP_FAKE_CMDS"
{ printf '== ` + name + ` %s\n' "$*"; env; } >>"$OVP_FAKE_ENV"
`
}

// The feed's keys. The usign key is well formed (42 bytes: "Ed", the key
// number and 32 key bytes); its fingerprint is the key number.
var (
	fakeKeyNum   = []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}
	fakeFP       = hex.EncodeToString(fakeKeyNum)
	testUsignPub = usignPub(fakeKeyNum)
	testApkPem   = "-----BEGIN PUBLIC KEY-----\nMFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEovpOMniavIZXzMqRRBq2n0Yd1A==\n-----END PUBLIC KEY-----\n"
)

func usignPub(keyNum []byte) string {
	blob := append([]byte("Ed"), keyNum...)
	blob = append(blob, []byte(strings.Repeat("k", 32))...)
	return "untrusted comment: public key " + hex.EncodeToString(keyNum) + "\n" + base64.StdEncoding.EncodeToString(blob) + "\n"
}

// fakeOpenWrt is a fake router below root with a feed server that has
// packages for 24.10/mipsel_24kc and 25.12/riscv64_generic only.
type fakeOpenWrt struct {
	root, bin, dir string
	feed           *httptest.Server
	feedFiles      map[string]string
	env            []string
}

type owRun struct {
	code  int
	out   string
	cmds  string // fake command and init script calls, one per line
	env   string // their environments
	uci   string // what "uci batch" read
	agent string // calls of the fake ovp-agent (see TestMain)
}

func mustWrite(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// newFakeOpenWrt makes a router with the package manager pm ("opkg" or
// "apk") and the package architecture arch, with LuCI and its Chinese
// translation when luci is set. The feed keys are trusted through the test
// hooks; use pinned() to run with the script's own pins instead.
func newFakeOpenWrt(t *testing.T, pm, arch string, luci bool) *fakeOpenWrt {
	t.Helper()
	lookSh(t)
	// The commands the test expects name the resolved path, as the script
	// does (on macOS the temporary directory is below a symlink).
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o := &fakeOpenWrt{root: filepath.Join(dir, "root"), bin: filepath.Join(dir, "bin"), dir: dir}
	mustWrite(t, filepath.Join(o.bin, "uci"), fakeUciSh, 0o755)
	mustWrite(t, filepath.Join(o.bin, "omniviewplus.init"), fakeInit("init"), 0o755)
	release := "DISTRIB_ID='OpenWrt'\nDISTRIB_RELEASE='24.10.8'\nDISTRIB_ARCH='" + arch + "'\n"
	if pm == "apk" {
		mustWrite(t, filepath.Join(o.bin, "apk"), fakeApkSh, 0o755)
		release = "DISTRIB_ID='OpenWrt'\nDISTRIB_RELEASE='25.12.6'\nDISTRIB_ARCH='" + arch + "'\n"
		if err := os.MkdirAll(filepath.Join(o.root, "etc/apk/keys"), 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		mustWrite(t, filepath.Join(o.bin, "opkg"), fakeOpkgSh, 0o755)
		mustWrite(t, filepath.Join(o.root, "etc/opkg.conf"), "dest root /\noption overlay_root /overlay\noption check_signature\n", 0o644)
		mustWrite(t, filepath.Join(o.root, "etc/opkg/customfeeds.conf"), "src/gz other http://x\n", 0o644)
	}
	mustWrite(t, filepath.Join(o.root, "etc/openwrt_release"), release, 0o644)
	mustWrite(t, filepath.Join(o.root, "etc/sysupgrade.conf"), "/etc/foo\n", 0o644)
	mustWrite(t, filepath.Join(o.root, "etc/init.d/rpcd"), fakeInit("rpcd"), 0o755)
	if luci {
		if err := os.MkdirAll(filepath.Join(o.root, "www/luci-static/resources"), 0o755); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, filepath.Join(o.root, "usr/lib/lua/luci/i18n/base.zh-cn.lmo"), "lmo", 0o644)
	}

	o.feedFiles = map[string]string{
		"/openwrt/omniviewplus-usign.pub":             testUsignPub,
		"/openwrt/omniviewplus-apk.pem":               testApkPem,
		"/openwrt/24.10/mipsel_24kc/Packages.gz":      "index",
		"/openwrt/25.12/riscv64_generic/packages.adb": "index",
	}
	o.feed = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := o.feedFiles[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(o.feed.Close)

	o.env = []string{
		"PATH=" + o.bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"OVP_INSTALL_DIR=" + filepath.Join(dir, "instbin"),
		"OVP_TEST_ROOT=" + o.root,
		"OVP_FAKE_BIN=" + o.bin,
		"OVP_FAKE_ARCH=" + arch,
		"OVP_TEST_FEED_USIGN_SHA256=" + hexSum([]byte(testUsignPub)),
		"OVP_TEST_FEED_APK_SHA256=" + hexSum([]byte(testApkPem)),
		// The test feed is a local http server.
		"OVP_TEST_FEED_HTTP=1",
	}
	return o
}

var feedDefaultRE = regexp.MustCompile(`(?m)^FEED_DEFAULT='[^']*'$`)

// defaultFeed returns the script with this router's test feed as the
// built-in feed address, for runs without --feed-url.
func (o *fakeOpenWrt) defaultFeed(t *testing.T, script string) string {
	t.Helper()
	if len(feedDefaultRE.FindAllString(script, -1)) != 1 {
		t.Fatal("install.sh does not have one FEED_DEFAULT line")
	}
	return feedDefaultRE.ReplaceAllString(script, "FEED_DEFAULT='"+o.feedURL()+"'")
}

func (o *fakeOpenWrt) feedURL() string { return o.feed.URL + "/openwrt" }

// pinned drops the test hooks that trust the feed keys, so that the pins in
// the script decide.
func (o *fakeOpenWrt) pinned() {
	var env []string
	for _, e := range o.env {
		if !strings.HasPrefix(e, "OVP_TEST_FEED_USIGN_SHA256=") && !strings.HasPrefix(e, "OVP_TEST_FEED_APK_SHA256=") {
			env = append(env, e)
		}
	}
	o.env = env
}

// run runs script with args and extra environment; the logs start empty.
func (o *fakeOpenWrt) run(t *testing.T, script string, extraEnv []string, args ...string) owRun {
	t.Helper()
	sh := lookSh(t)
	logs := t.TempDir()
	path := filepath.Join(logs, "install.sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{
		"OVP_FAKE_CMDS": filepath.Join(logs, "cmds.log"),
		"OVP_FAKE_ENV":  filepath.Join(logs, "env.log"),
		"OVP_FAKE_UCI":  filepath.Join(logs, "uci.log"),
		"OVP_FAKE_LOG":  filepath.Join(logs, "agent.log"),
	}
	cmd := exec.Command(sh, append([]string{path}, args...)...)
	cmd.Env = append(append([]string{}, os.Environ()...), o.env...)
	for k, v := range names {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Env = append(cmd.Env, extraEnv...)
	out, err := cmd.CombinedOutput()
	r := owRun{out: string(out)}
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, _ := os.ReadFile(names[name])
		return string(b)
	}
	r.cmds, r.env, r.uci, r.agent = read("OVP_FAKE_CMDS"), read("OVP_FAKE_ENV"), read("OVP_FAKE_UCI"), read("OVP_FAKE_LOG")
	return r
}

// install runs the rendered script.
func (o *fakeOpenWrt) install(t *testing.T, args ...string) owRun {
	t.Helper()
	return o.run(t, render(installSh, ""), nil, args...)
}

func (o *fakeOpenWrt) path(rel string) string { return filepath.Join(o.root, rel) }

func (o *fakeOpenWrt) read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(o.path(rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func (o *fakeOpenWrt) gone(t *testing.T, rel string) {
	t.Helper()
	if _, err := os.Lstat(o.path(rel)); !os.IsNotExist(err) {
		t.Errorf("%s still exists", rel)
	}
}

func (o *fakeOpenWrt) exists(t *testing.T, rel string) {
	t.Helper()
	if _, err := os.Lstat(o.path(rel)); err != nil {
		t.Errorf("%s: %v", rel, err)
	}
}

func (o *fakeOpenWrt) mode(t *testing.T, rel string) os.FileMode {
	t.Helper()
	info, err := os.Stat(o.path(rel))
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func hasLine(log, line string) bool {
	return strings.Contains("\n"+log, "\n"+line+"\n")
}

// inOrder reports whether the lines appear in log in the given order.
func inOrder(log string, lines ...string) bool {
	rest := "\n" + log
	for _, l := range lines {
		i := strings.Index(rest, "\n"+l+"\n")
		if i < 0 {
			return false
		}
		rest = rest[i+len(l)+1:]
	}
	return true
}

// noSecret fails the test when a token shows up anywhere but on uci's
// stdin: in the output, on a command line or in an environment (C2, C14).
func noSecret(t *testing.T, r owRun, tokens ...string) {
	t.Helper()
	for _, tok := range tokens {
		if strings.Contains(r.out, tok) {
			t.Errorf("the output holds the token %q:\n%s", tok, r.out)
		}
		if strings.Contains(r.cmds, tok) {
			t.Errorf("a command line holds the token %q:\n%s", tok, r.cmds)
		}
		if strings.Contains(r.env, tok) {
			t.Errorf("the environment of opkg, apk, uci or an init script holds the token %q", tok)
		}
	}
}

var (
	pinUsignRE = regexp.MustCompile(`(?m)^FEED_USIGN_SHA256='[0-9a-f]{64}'$`)
	pinApkRE   = regexp.MustCompile(`(?m)^FEED_APK_SHA256='[0-9a-f]{64}'$`)
)

// withPins returns the script with the given pinned key hashes.
func withPins(t *testing.T, usign, apk string) string {
	t.Helper()
	s := render(installSh, "")
	if len(pinUsignRE.FindAllString(s, -1)) != 1 || len(pinApkRE.FindAllString(s, -1)) != 1 {
		t.Fatal("install.sh does not have one FEED_USIGN_SHA256 and one FEED_APK_SHA256 line")
	}
	s = pinUsignRE.ReplaceAllString(s, "FEED_USIGN_SHA256='"+usign+"'")
	return pinApkRE.ReplaceAllString(s, "FEED_APK_SHA256='"+apk+"'")
}

const zeros = "0000000000000000000000000000000000000000000000000000000000000000"

// The pins in the repository are the all-zero placeholder until the
// maintainer generates the feed keys (Task 8); the checks below must then
// keep the feed unused.
func TestInstallShFeedPinsArePlaceholdersOrHashes(t *testing.T) {
	for _, re := range []*regexp.Regexp{pinUsignRE, pinApkRE} {
		if n := len(re.FindAllString(installSh, -1)); n != 1 {
			t.Errorf("%s matches %d lines, want 1", re, n)
		}
	}
	if !strings.Contains(installSh, "FEED_PLACEHOLDER='"+zeros+"'\n") {
		t.Error("the placeholder value is missing")
	}
}

func TestInstallShOpenWrtOpkgFeed(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", true)
	r := o.install(t, "--hub", "http://hub.test:4399", "--token", "tok-123", "--name", "r '1'", "--feed-url", o.feedURL()+"/")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if !strings.Contains(r.out, "OpenWrt: package manager opkg, package architecture mipsel_24kc") {
		t.Errorf("output:\n%s", r.out)
	}
	wantConf := "src/gz other http://x\n# omniviewplus key " + fakeFP + "\nsrc/gz omniviewplus " + o.feedURL() + "/24.10/mipsel_24kc\n"
	if got := o.read(t, "etc/opkg/customfeeds.conf"); got != wantConf {
		t.Errorf("customfeeds.conf:\n%s\nwant:\n%s", got, wantConf)
	}
	if got := o.read(t, "etc/opkg/keys/"+fakeFP); got != testUsignPub {
		t.Errorf("key file = %q", got)
	}
	if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n/etc/opkg/keys/"+fakeFP+"\n" {
		t.Errorf("sysupgrade.conf = %q", got)
	}
	cfg := "uci -q -c " + o.root + "/etc/config "
	if !inOrder(r.cmds,
		"opkg update",
		"opkg install --noaction omniviewplus-agent",
		"opkg install --noaction omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn",
		"opkg install omniviewplus-agent",
		"opkg install luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn",
		cfg+"batch",
		cfg+"get omniviewplus.main.hub",
		cfg+"get omniviewplus.main.enabled",
		"init enable",
		"init restart",
	) {
		t.Errorf("unexpected command sequence:\n%s", r.cmds)
	}
	// The file is private before the batch with the token runs.
	wantBatch := "== batch -rw-------\n" +
		"set omniviewplus.main=agent\n" +
		"set omniviewplus.main.hub='http://hub.test:4399'\n" +
		"set omniviewplus.main.token='tok-123'\n" +
		"delete omniviewplus.main.enroll_token\n" +
		`set omniviewplus.main.name='r '\''1'\'''` + "\n" +
		"set omniviewplus.main.enabled='1'\n" +
		"commit omniviewplus\n"
	if r.uci != wantBatch {
		t.Errorf("uci batch read:\n%s\nwant:\n%s", r.uci, wantBatch)
	}
	// The token goes in only once the file is private.
	if m := o.mode(t, "etc/config/omniviewplus"); m != 0o600 {
		t.Errorf("/etc/config/omniviewplus has mode %v, want 0600", m)
	}
	noSecret(t, r, "tok-123")
	if r.agent != "" || strings.Contains(r.out, "downloaded ovp-agent") {
		t.Errorf("the plain binary must not be installed when the feed works:\n%s", r.agent)
	}
}

func TestInstallShOpenWrtApkFeed(t *testing.T) {
	o := newFakeOpenWrt(t, "apk", "riscv64_generic", false)
	r := o.install(t, "--hub", "http://hub.test:4399", "--enroll-token", "enr-1", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if got := o.read(t, "etc/apk/repositories.d/omniviewplus.list"); got != o.feedURL()+"/25.12/riscv64_generic/packages.adb\n" {
		t.Errorf("omniviewplus.list = %q", got)
	}
	if got := o.read(t, "etc/apk/keys/omniviewplus.pem"); got != testApkPem {
		t.Errorf("apk key = %q", got)
	}
	if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n/etc/apk/keys/omniviewplus.pem\n/etc/apk/repositories.d/omniviewplus.list\n" {
		t.Errorf("sysupgrade.conf = %q", got)
	}
	if _, err := os.Stat(o.path("etc/opkg")); !os.IsNotExist(err) {
		t.Error("opkg's configuration was touched")
	}
	cfg := "uci -q -c " + o.root + "/etc/config "
	if !inOrder(r.cmds, "apk --print-arch", "apk update", "apk add -s omniviewplus-agent", "apk add omniviewplus-agent", cfg+"batch", "init enable", "init restart") {
		t.Errorf("unexpected command sequence:\n%s", r.cmds)
	}
	if !strings.Contains(r.uci, "set omniviewplus.main.enroll_token='enr-1'\ndelete omniviewplus.main.token\n") {
		t.Errorf("uci batch:\n%s", r.uci)
	}
	if strings.Contains(r.uci, "omniviewplus.main.name") || strings.Contains(r.uci, "probe_write") {
		t.Error("name and probe_write must stay untouched when not given")
	}
	noSecret(t, r, "enr-1")
}

// C2/C14: a token from the environment or the command line never reaches
// opkg, apk, uci or the init script, neither on their command lines nor in
// their environments, and is never printed.
func TestInstallShOpenWrtTokensStayOffCommandLinesAndEnvironments(t *testing.T) {
	for _, pm := range []string{"opkg", "apk"} {
		t.Run(pm, func(t *testing.T) {
			arch := map[string]string{"opkg": "mipsel_24kc", "apk": "riscv64_generic"}[pm]
			o := newFakeOpenWrt(t, pm, arch, true)
			r := o.run(t, render(installSh, ""), []string{"OVP_TOKEN=ovp_dev_EnvSecret1", "OVP_ENROLL_TOKEN=ovp_enr_EnvSecret2"},
				"--hub", "https://hub.test", "--feed-url", o.feedURL())
			if r.code != 0 {
				t.Fatalf("exit %d\n%s", r.code, r.out)
			}
			noSecret(t, r, "ovp_dev_EnvSecret1", "ovp_enr_EnvSecret2")
			if !strings.Contains(r.uci, "set omniviewplus.main.token='ovp_dev_EnvSecret1'\n") ||
				!strings.Contains(r.uci, "set omniviewplus.main.enroll_token='ovp_enr_EnvSecret2'\n") ||
				strings.Contains(r.uci, "delete") {
				t.Errorf("uci batch:\n%s", r.uci)
			}
			if !strings.Contains(r.env, "== init restart") || !strings.Contains(r.env, "== uci ") {
				t.Fatalf("the fakes did not log their environment:\n%s", r.cmds)
			}

			o2 := newFakeOpenWrt(t, pm, arch, false)
			r = o2.install(t, "--hub", "https://hub.test", "--token=ovp_dev_FlagSecret3", "--feed-url", o2.feedURL())
			if r.code != 0 {
				t.Fatalf("exit %d\n%s", r.code, r.out)
			}
			noSecret(t, r, "ovp_dev_FlagSecret3")
		})
	}
}

// A token that needs quoting is not one the hub issues: refused, unechoed.
func TestInstallShOpenWrtRejectsOddTokens(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	for _, tok := range []string{"x'y", "x y", "a\nb", "ä"} {
		r := o.install(t, "--hub", "http://hub.test", "--token", tok, "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "the device token is not one the hub issues") || strings.Contains(r.out, tok) {
			t.Errorf("token %q: exit %d\n%s", tok, r.code, r.out)
		}
		if r.cmds != "" {
			t.Errorf("token %q: commands ran:\n%s", tok, r.cmds)
		}
	}
	r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--name", "a\nb", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "must not contain control characters") {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
}

// P3-d: on the feed path --probe-write sets the UCI option probe_write.
func TestInstallShOpenWrtProbeWrite(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--probe-write"}, "set omniviewplus.main.probe_write='1'\n"},
		{[]string{"--probe-write=false"}, "set omniviewplus.main.probe_write='0'\n"},
		{[]string{"--probe-write", "--probe-write=0"}, "set omniviewplus.main.probe_write='0'\n"},
	} {
		o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
		r := o.install(t, append([]string{"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL()}, c.args...)...)
		if r.code != 0 || !strings.Contains(r.uci, c.want) {
			t.Errorf("%q: exit %d\n%s\nuci:\n%s", c.args, r.code, r.out, r.uci)
		}
	}
	// The grants have no meaning where the agent runs as root.
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--enable-docker", "--feed-url", o.feedURL())
	if r.code != 0 || !strings.Contains(r.out, "do nothing on OpenWrt") {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
}

// Without --feed-url, a feed that has nothing for this router leads to the
// plain binary, and the output says why (m2).
func TestInstallShOpenWrtFallsBackToBinary(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "aarch64_cortex-a72", false) // the feed has nothing for it
	hub, _ := agentHub(t)
	r := o.run(t, o.defaultFeed(t, render(installSh, "")), nil, "--hub", hub.URL, "--token", "tok-123")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{"the feed has no packages for aarch64_cortex-a72: " + o.feedURL() + "/24.10/aarch64_cortex-a72/",
		"installing the plain binary instead (as with --no-feed)"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	if want := argv("install", "--hub", hub.URL) + "env OVP_TOKEN=tok-123 OVP_ENROLL_TOKEN=\n"; !strings.Contains(r.agent, want) {
		t.Errorf("the binary was not installed:\n%s", r.agent)
	}
	if strings.Contains(r.cmds, "opkg install") || r.uci != "" {
		t.Errorf("opkg install and uci must not run without a feed:\n%s", r.cmds)
	}
	if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
		t.Errorf("customfeeds.conf changed: %q", got)
	}
}

func TestInstallShOpenWrtNoFeed(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", true)
	hub, _ := agentHub(t)
	r := o.install(t, "--hub", hub.URL, "--token", "tok-123", "--no-feed", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if !strings.Contains(r.out, "--no-feed: installing the plain binary") {
		t.Errorf("output:\n%s", r.out)
	}
	if r.cmds != "" {
		t.Errorf("--no-feed must not call opkg or uci:\n%s", r.cmds)
	}
	if want := argv("install", "--hub", hub.URL) + "env OVP_TOKEN=tok-123 OVP_ENROLL_TOKEN=\n"; !strings.Contains(r.agent, want) {
		t.Errorf("the binary was not installed:\n%s", r.agent)
	}
	if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
		t.Errorf("customfeeds.conf changed: %q", got)
	}

	// --no-service keeps its meaning: the binary only, no packages.
	r = o.install(t, "--hub", hub.URL, "--no-service", "--feed-url", o.feedURL())
	if r.code != 0 || !strings.Contains(r.out, "--no-service: installing the plain binary, not the packages") || r.cmds != "" {
		t.Fatalf("exit %d\n%s\n%s", r.code, r.out, r.cmds)
	}
}

// With the package installed, the plain binary is not put over it.
func TestInstallShOpenWrtNoBinaryOverThePackage(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	if r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL()); r.code != 0 {
		t.Fatalf("install: exit %d\n%s", r.code, r.out)
	}
	hub, _ := agentHub(t)
	for _, args := range [][]string{{"--no-feed"}, {"--no-service"}} {
		r := o.install(t, append([]string{"--hub", hub.URL, "--token", "t"}, args...)...)
		if r.code == 0 || !strings.Contains(r.out, "the omniviewplus-agent package is installed") || r.agent != "" {
			t.Errorf("%q: exit %d\n%s\nagent: %s", args, r.code, r.out, r.agent)
		}
	}
	if got := o.read(t, "usr/bin/ovp-agent"); got != "pkg-binary\n" {
		t.Errorf("the package's binary was replaced: %q", got)
	}
}

func TestInstallShOpenWrtKeyPins(t *testing.T) {
	usignSum, apkSum := hexSum([]byte(testUsignPub)), hexSum([]byte(testApkPem))

	t.Run("placeholder: plain binary", func(t *testing.T) {
		o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
		o.pinned()
		hub, _ := agentHub(t)
		// The pins are set to the placeholder here, whatever install.sh holds.
		r := o.run(t, o.defaultFeed(t, withPins(t, zeros, zeros)), nil, "--hub", hub.URL, "--token", "t")
		if r.code != 0 || !strings.Contains(r.out, "this install.sh has no pinned feed key yet") ||
			!strings.Contains(r.out, "installing the plain binary instead") || !strings.Contains(r.agent, argv("install", "--hub", hub.URL)) {
			t.Fatalf("exit %d\n%s\nagent:\n%s", r.code, r.out, r.agent)
		}
		if r.cmds != "" {
			t.Errorf("commands ran:\n%s", r.cmds)
		}
	})
	t.Run("placeholder with --feed-url: refused", func(t *testing.T) {
		o := newFakeOpenWrt(t, "apk", "riscv64_generic", false)
		o.pinned()
		r := o.run(t, withPins(t, zeros, zeros), nil, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "feed key not set") || !strings.Contains(r.out, "--no-feed") {
			t.Fatalf("exit %d\n%s", r.code, r.out)
		}
		if r.agent != "" || strings.Contains(r.cmds, "apk add") {
			t.Errorf("something was installed:\n%s%s", r.cmds, r.agent)
		}
	})
	t.Run("matching usign pin", func(t *testing.T) {
		o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
		o.pinned()
		r := o.run(t, withPins(t, usignSum, zeros), nil, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code != 0 || !hasLine(r.cmds, "opkg install omniviewplus-agent") || strings.Contains(r.out, "OVP_TEST_FEED_USIGN_SHA256") {
			t.Fatalf("exit %d\n%s\n%s", r.code, r.out, r.cmds)
		}
	})
	t.Run("matching apk pin", func(t *testing.T) {
		o := newFakeOpenWrt(t, "apk", "riscv64_generic", false)
		o.pinned()
		r := o.run(t, withPins(t, zeros, apkSum), nil, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code != 0 || !hasLine(r.cmds, "apk add omniviewplus-agent") {
			t.Fatalf("exit %d\n%s\n%s", r.code, r.out, r.cmds)
		}
	})
	// The usign key number is random and can be copied into any key (C1):
	// a key with our key number but other key bytes is refused.
	t.Run("same fingerprint, other key", func(t *testing.T) {
		o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
		o.pinned()
		forged := strings.Replace(testUsignPub, base64.StdEncoding.EncodeToString([]byte("kkk")), base64.StdEncoding.EncodeToString([]byte("kkj")), 1)
		if forged == testUsignPub {
			t.Fatal("the forged key equals the real one")
		}
		o.feedFiles["/openwrt/omniviewplus-usign.pub"] = forged
		r := o.run(t, withPins(t, usignSum, zeros), nil, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "the key served by "+o.feedURL()+" does not match the key pinned in install.sh") {
			t.Fatalf("exit %d\n%s", r.code, r.out)
		}
		if r.cmds != "" || r.agent != "" {
			t.Errorf("nothing may run after a key mismatch:\n%s%s", r.cmds, r.agent)
		}
		if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
			t.Errorf("customfeeds.conf changed: %q", got)
		}
		o.gone(t, "etc/opkg/keys")
	})
	t.Run("other apk key", func(t *testing.T) {
		o := newFakeOpenWrt(t, "apk", "riscv64_generic", false)
		o.pinned()
		r := o.run(t, withPins(t, zeros, strings.Repeat("ab", 32)), nil, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "does not match the key pinned in install.sh") || strings.Contains(r.cmds, "apk add") {
			t.Fatalf("exit %d\n%s\n%s", r.code, r.out, r.cmds)
		}
		o.gone(t, "etc/apk/keys/omniviewplus.pem")
	})
	t.Run("test hook", func(t *testing.T) {
		o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
		r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code != 0 || !strings.Contains(r.out, "WARNING: test hook OVP_TEST_FEED_USIGN_SHA256") {
			t.Fatalf("exit %d\n%s", r.code, r.out)
		}
		r = o.run(t, render(installSh, ""), []string{"OVP_TEST_FEED_USIGN_SHA256=xyz"}, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "OVP_TEST_FEED_USIGN_SHA256 must be 64 lower-case hex digits") {
			t.Fatalf("exit %d\n%s", r.code, r.out)
		}
	})
	t.Run("not a usign key", func(t *testing.T) {
		o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
		bad := "untrusted comment: x\nnot base64 at all\n"
		o.feedFiles["/openwrt/omniviewplus-usign.pub"] = bad
		r := o.run(t, render(installSh, ""), []string{"OVP_TEST_FEED_USIGN_SHA256=" + hexSum([]byte(bad))},
			"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "is not a usign public key") || r.cmds != "" {
			t.Fatalf("exit %d\n%s\n%s", r.code, r.out, r.cmds)
		}
	})
}

// The key file name is the fingerprint "usign -F" prints: the key number,
// in order, as 16 hex digits.
func TestInstallShOpenWrtUsignFingerprint(t *testing.T) {
	num := []byte{0xd3, 0x10, 0xc6, 0xf2, 0x83, 0x3e, 0x97, 0xf7}
	pub := usignPub(num)
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	o.feedFiles["/openwrt/omniviewplus-usign.pub"] = pub
	r := o.run(t, render(installSh, ""), []string{"OVP_TEST_FEED_USIGN_SHA256=" + hexSum([]byte(pub))},
		"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if got := o.read(t, "etc/opkg/keys/d310c6f2833e97f7"); got != pub {
		t.Errorf("key file = %q", got)
	}
}

// opkg without "option check_signature" would not check the feed at all.
func TestInstallShOpenWrtNeedsOpkgSignatureCheck(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	mustWrite(t, o.path("etc/opkg.conf"), "dest root /\n# option check_signature\n", 0o644)
	r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "opkg does not check package signatures") || r.cmds != "" {
		t.Fatalf("exit %d\n%s\n%s", r.code, r.out, r.cmds)
	}
}

// P3-s: the feed has no package for ARMv7 without an FPU or x86 without
// SSE2. The architecture name only decides about the feed: the plain
// binary is then checked on the CPU itself (m4).
func TestInstallShOpenWrtUnsupportedTargets(t *testing.T) {
	hub, _ := agentHub(t)
	for _, arch := range []string{"arm_cortex-a9", "arm_cortex-a7", "i386_pentium-mmx"} {
		o := newFakeOpenWrt(t, "opkg", arch, false)
		r := o.run(t, o.defaultFeed(t, render(installSh, "")), nil, "--hub", hub.URL, "--token", "t")
		if r.code != 0 || !strings.Contains(r.out, "the feed has no package for "+arch) || r.cmds != "" ||
			!strings.Contains(r.agent, argv("install", "--hub", hub.URL)) {
			t.Errorf("%s: exit %d\n%s", arch, r.code, r.out)
		}
		r = o.install(t, "--hub", hub.URL, "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "--feed-url was given") || r.agent != "" {
			t.Errorf("%s with --feed-url: exit %d\n%s", arch, r.code, r.out)
		}
	}
	for _, arch := range []string{"arm_cortex-a9_vfpv3-d16", "arm_cortex-a7_neon-vfpv4", "i386_pentium4"} {
		o := newFakeOpenWrt(t, "opkg", arch, false)
		r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL(), "--dry-run")
		if r.code != 0 || !strings.Contains(r.out, "[dry-run] add the feed") {
			t.Errorf("%s: exit %d\n%s", arch, r.code, r.out)
		}
	}
}

// m4: the plain binary is refused on a CPU that Go's runtime would reject
// at once: ARMv7 without VFPv3, x86 without SSE2, as /proc/cpuinfo says.
func TestInstallShOpenWrtChecksTheCPU(t *testing.T) {
	if runtime.GOOS != "linux" {
		// The fake uname makes the script expect an ELF executable, and
		// the fake agent is this test binary.
		t.Skip("needs a Linux host: the fake agent must be an ELF executable")
	}
	agent := fakeAgent(t)
	for _, c := range []struct {
		machine, goArch, cpuinfo string
		ok                       bool
	}{
		{"armv7l", "armv7", "processor\t: 0\nFeatures\t: half thumb fastmult vfp edsp tls\n", false},
		{"armv7l", "armv7", "processor\t: 0\nFeatures\t: half thumb fastmult vfp edsp neon vfpv3 tls vfpv4 idiva\n", true},
		{"armv7l", "armv7", "Features\t: swp half thumb fastmult vfp edsp vfpv3 vfpv3d16\n", true},
		{"i686", "386", "flags\t\t: fpu vme de pse tsc msr cx8 mmx\n", false},
		{"i686", "386", "flags\t\t: fpu vme de mmx fxsr sse sse2\n", true},
	} {
		o := newFakeOpenWrt(t, "opkg", "arm_cortex-a7", false)
		mustWrite(t, filepath.Join(o.bin, "uname"), "#!/bin/sh\ncase \"$1\" in -m) echo "+c.machine+" ;; *) echo Linux ;; esac\n", 0o755)
		mustWrite(t, o.path("proc/cpuinfo"), c.cpuinfo, 0o644)
		name := "ovp-agent_9.9.9_linux_" + c.goArch
		hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent})
		r := o.install(t, "--hub", hub.URL, "--token", "t", "--no-feed")
		if c.ok {
			if r.code != 0 || !strings.Contains(r.agent, argv("install", "--hub", hub.URL)) {
				t.Errorf("%s %q: exit %d\n%s", c.machine, c.cpuinfo, r.code, r.out)
			}
			continue
		}
		if r.code == 0 || !strings.Contains(r.out, "ovp-agent cannot run on this CPU") || r.agent != "" {
			t.Errorf("%s %q: exit %d\n%s", c.machine, c.cpuinfo, r.code, r.out)
		}
	}
}

func TestInstallShOpenWrtDryRun(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", true)
	r := o.install(t, "--hub", "http://hub.test:4399", "--enroll-token", "enr-secret", "--feed-url", o.feedURL(), "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{
		"[dry-run] check the feed key " + o.feedURL() + "/omniviewplus-usign.pub against the SHA-256 pinned in install.sh",
		"[dry-run] add the feed " + o.feedURL() + "/24.10/mipsel_24kc/",
		"[dry-run] opkg: install omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn",
		"[dry-run] if the feed has no packages for mipsel_24kc, install the plain binary:",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("dry-run output lacks %q:\n%s", want, r.out)
		}
	}
	if strings.Contains(r.out, "enr-secret") {
		t.Error("dry-run must not print the token")
	}
	if r.cmds != "" {
		t.Errorf("dry-run ran commands:\n%s", r.cmds)
	}
	o.gone(t, "etc/opkg/keys")
}

// P3-b: an install made with --no-feed (or "ovp-agent install") is moved to
// the package. Its service is stopped and removed through its init script,
// root's file; the old binary is deleted, never run (A6). The device token
// and machine ID are carried over, so the router stays the same device and
// needs no new token (P3-u); the old config.yaml is put aside (A14).
func TestInstallShOpenWrtReplacesBinaryInstall(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	mustWrite(t, o.path("etc/init.d/ovp-agent"), fakeInit("legacy-init"), 0o755)
	mustWrite(t, o.path("usr/bin/ovp-agent"), string(testBinary(t)), 0o755)
	mustWrite(t, o.path("usr/bin/ovp-agent.bak"), "old", 0o755)
	mustWrite(t, o.path("etc/ovp-agent/state.json"), `{"device_id":"d1"}`, 0o600)
	mustWrite(t, o.path("etc/ovp-agent/machine-id"), "m1", 0o600)
	mustWrite(t, o.path("etc/ovp-agent/config.yaml"), "hub: http://hub.test\n", 0o644)
	mustWrite(t, o.path("usr/bin/ovp-agent.failed"), "old", 0o755)
	mustWrite(t, o.path("usr/bin/.ovp-agent-upgrade-1"), "keep", 0o600)

	r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if r.agent != "" {
		t.Errorf("the old binary was run: %q", r.agent)
	}
	// The package manager confirms it can install the agent before the
	// script install is touched (I-1).
	if !inOrder(r.cmds, "opkg install --noaction omniviewplus-agent", "legacy-init enabled", "legacy-init stop", "legacy-init disable",
		"opkg install omniviewplus-agent", "init restart") {
		t.Errorf("unexpected command sequence:\n%s", r.cmds)
	}
	o.gone(t, "etc/init.d/ovp-agent")
	o.gone(t, "usr/bin/ovp-agent.bak")
	o.gone(t, "usr/bin/ovp-agent.failed")
	o.exists(t, "usr/bin/.ovp-agent-upgrade-1")
	if got := o.read(t, "usr/bin/ovp-agent"); got != "pkg-binary\n" {
		t.Errorf("/usr/bin/ovp-agent = %q, want the package's", got)
	}
	for rel, want := range map[string]string{"etc/omniviewplus/state.json": `{"device_id":"d1"}`, "etc/omniviewplus/machine-id": "m1"} {
		if got := o.read(t, rel); got != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
		if m := o.mode(t, rel); m != 0o600 {
			t.Errorf("%s has mode %v, want 0600", rel, m)
		}
	}
	o.gone(t, "etc/ovp-agent/config.yaml")
	if got := o.read(t, "etc/ovp-agent/config.yaml.replaced-by-package"); got != "hub: http://hub.test\n" {
		t.Errorf("config.yaml.replaced-by-package = %q", got)
	}
	// It may hold the old device token (m7).
	if m := o.mode(t, "etc/ovp-agent/config.yaml.replaced-by-package"); m != 0o600 {
		t.Errorf("config.yaml.replaced-by-package has mode %v, want 0600", m)
	}
	o.exists(t, "etc/ovp-agent/state.json")
	if strings.Contains(r.uci, "token") {
		t.Errorf("an enrolled router keeps its tokens when none is given:\n%s", r.uci)
	}
	if !strings.Contains(r.out, "no token given") {
		t.Errorf("output:\n%s", r.out)
	}

	// A state file already in /etc/omniviewplus is kept.
	mustWrite(t, o.path("etc/ovp-agent/state.json"), `{"device_id":"old"}`, 0o600)
	if r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL()); r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if got := o.read(t, "etc/omniviewplus/state.json"); got != `{"device_id":"d1"}` {
		t.Errorf("state.json was overwritten: %q", got)
	}
}

// Without a token and without a saved one there is nothing to start with.
func TestInstallShOpenWrtNeedsATokenUntilEnrolled(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "one of --token or --enroll-token is required") || r.cmds != "" {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	mustWrite(t, o.path("etc/omniviewplus/state.json"), "", 0o600)
	if r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL()); r.code == 0 {
		t.Fatalf("an empty state file counts as enrolled:\n%s", r.out)
	}
	mustWrite(t, o.path("etc/omniviewplus/state.json"), "{}", 0o600)
	if r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL()); r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}

	// A device token stored in /etc/config/omniviewplus counts as well
	// (I-1); an enrollment token alone does not: the agent has not
	// enrolled with it yet.
	o = newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	mustWrite(t, o.path("etc/config/omniviewplus"), "config agent 'main'\nomniviewplus.main.enroll_token='ovp_enr_A'\n", 0o600)
	if r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL()); r.code == 0 {
		t.Fatalf("a stored enrollment token counts as enrolled:\n%s", r.out)
	}
	mustWrite(t, o.path("etc/config/omniviewplus"), "config agent 'main'\nomniviewplus.main.token='ovp_dev_A'\n", 0o600)
	r = o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	noSecret(t, r, "ovp_dev_A")
}

// installedToken is the device token installedOpenWrt installs with.
const installedToken = "ovp_dev_Installed1"

// installedOpenWrt returns a router with the packages installed from the
// feed with a device token, as the panel's Add device hands out, and the
// files the service makes at run time. The agent writes no state.json for a
// device token: it saves one only when the hub issues a token at
// enrollment (I-1).
func installedOpenWrt(t *testing.T, pm, arch string, luci bool) *fakeOpenWrt {
	t.Helper()
	o := newFakeOpenWrt(t, pm, arch, luci)
	if r := o.install(t, "--hub", "http://hub.test:4399", "--token", installedToken, "--feed-url", o.feedURL()); r.code != 0 {
		t.Fatalf("install: exit %d\n%s", r.code, r.out)
	}
	mustWrite(t, o.path("var/run/ovp-agent/status.json"), "{}", 0o644)
	mustWrite(t, o.path("var/run/ovp-agent/credentials.yaml"), "token: '"+installedToken+"'\n", 0o600)
	return o
}

// I-1: a router added with a device token has its token in
// /etc/config/omniviewplus and no state.json. That counts as enrolled, so
// the re-run without a token works: on the installed package, and after a
// sysupgrade that removed the package but kept the configuration (P3-aa).
// The stored token is kept as it is and never shown.
func TestInstallShOpenWrtDeviceTokenRerun(t *testing.T) {
	for _, pm := range []string{"opkg", "apk"} {
		arch := map[string]string{"opkg": "mipsel_24kc", "apk": "riscv64_generic"}[pm]
		o := installedOpenWrt(t, pm, arch, false)
		o.gone(t, "etc/omniviewplus/state.json")
		for _, step := range []string{"package installed", "after a sysupgrade"} {
			if step == "after a sysupgrade" {
				// A sysupgrade drops the package's files; conffiles and
				// sysupgrade.conf keep the configuration and the feed.
				for _, p := range []string{".pkg", "usr/bin/ovp-agent", "usr/share/ovp-agent", "etc/init.d/omniviewplus"} {
					if err := os.RemoveAll(o.path(p)); err != nil {
						t.Fatal(err)
					}
				}
			}
			r := o.install(t, "--hub", "http://hub.test:4399", "--feed-url", o.feedURL())
			if r.code != 0 {
				t.Fatalf("%s, %s: exit %d\n%s", pm, step, r.code, r.out)
			}
			if !strings.Contains(r.out, "no token given") {
				t.Errorf("%s, %s: output:\n%s", pm, step, r.out)
			}
			if strings.Contains(r.uci, "token") {
				t.Errorf("%s, %s: the stored token was changed:\n%s", pm, step, r.uci)
			}
			if !strings.Contains(r.cmds, "init restart") {
				t.Errorf("%s, %s: the service was not started:\n%s", pm, step, r.cmds)
			}
			if got := o.read(t, "etc/config/omniviewplus"); !strings.Contains(got, "omniviewplus.main.token='"+installedToken+"'\n") {
				t.Errorf("%s, %s: the configuration lost the token:\n%s", pm, step, got)
			}
			noSecret(t, r, installedToken)
		}
	}
}

// legacyRouter is a script install made with a device token: its init
// script, the old binary, the machine ID and a config.yaml with the token,
// but no state.json.
func legacyRouter(t *testing.T, config string) *fakeOpenWrt {
	t.Helper()
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	mustWrite(t, o.path("etc/init.d/ovp-agent"), fakeInit("legacy-init"), 0o755)
	mustWrite(t, o.path("usr/bin/ovp-agent"), string(testBinary(t)), 0o755)
	mustWrite(t, o.path("etc/ovp-agent/machine-id"), "m1", 0o600)
	mustWrite(t, o.path("etc/ovp-agent/config.yaml"), config, 0o600)
	return o
}

// I-1: the takeover of a script install made with a device token. The
// token: line of its config.yaml is carried into /etc/config/omniviewplus
// on uci batch's stdin only: never on a command line, in an environment or
// in the output.
func TestInstallShOpenWrtTakeoverCarriesTheDeviceToken(t *testing.T) {
	const tok = "ovp_dev_Legacy1"
	for _, line := range []string{
		"token: " + tok,
		`token: "` + tok + `"`,
		"token: '" + tok + "'",
		"token:   " + tok + " \t",
	} {
		o := legacyRouter(t, "hub: http://hub.test\n"+line+"\nname: r1\n")
		r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL())
		if r.code != 0 {
			t.Fatalf("%q: exit %d\n%s", line, r.code, r.out)
		}
		if !strings.Contains(r.uci, "set omniviewplus.main.token='"+tok+"'\ndelete omniviewplus.main.enroll_token\n") {
			t.Errorf("%q: uci batch:\n%s", line, r.uci)
		}
		if got := o.read(t, "etc/config/omniviewplus"); !strings.Contains(got, "omniviewplus.main.token='"+tok+"'\n") {
			t.Errorf("%q: configuration:\n%s", line, got)
		}
		noSecret(t, r, tok)
		if !strings.Contains(r.out, "/etc/ovp-agent/config.yaml") {
			t.Errorf("%q: the output does not say where the token came from:\n%s", line, r.out)
		}
		if !inOrder(r.cmds, "legacy-init stop", "legacy-init disable", "opkg install omniviewplus-agent", "init restart") {
			t.Errorf("%q: unexpected command sequence:\n%s", line, r.cmds)
		}
		o.gone(t, "etc/ovp-agent/config.yaml")
		o.exists(t, "etc/ovp-agent/config.yaml.replaced-by-package")
		o.gone(t, "etc/omniviewplus/state.json")
		if got := o.read(t, "etc/omniviewplus/machine-id"); got != "m1" {
			t.Errorf("%q: machine-id = %q", line, got)
		}
	}

	// The dry run says so, without the token, and changes nothing.
	o := legacyRouter(t, "hub: http://hub.test\ntoken: "+tok+"\n")
	r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL(), "--dry-run")
	if r.code != 0 || !strings.Contains(r.out, "[dry-run] carry the script install's device token") || r.cmds != "" {
		t.Errorf("dry run: exit %d\n%s\n%s", r.code, r.out, r.cmds)
	}
	noSecret(t, r, tok)
	o.exists(t, "etc/ovp-agent/config.yaml")
}

// A token given on the command line, or one already stored in
// /etc/config/omniviewplus, wins over the script install's token.
func TestInstallShOpenWrtTakeoverKeepsAGivenOrStoredToken(t *testing.T) {
	const tok = "ovp_dev_Legacy1"
	o := legacyRouter(t, "hub: http://hub.test\ntoken: "+tok+"\n")
	r := o.install(t, "--hub", "http://hub.test", "--enroll-token", "ovp_enr_Given1", "--feed-url", o.feedURL())
	if r.code != 0 || strings.Contains(r.uci, tok) ||
		!strings.Contains(r.uci, "set omniviewplus.main.enroll_token='ovp_enr_Given1'\ndelete omniviewplus.main.token\n") {
		t.Errorf("--enroll-token: exit %d\n%s\nuci:\n%s", r.code, r.out, r.uci)
	}

	o = legacyRouter(t, "hub: http://hub.test\ntoken: "+tok+"\n")
	mustWrite(t, o.path("etc/config/omniviewplus"), "config agent 'main'\nomniviewplus.main.token='ovp_dev_Stored1'\n", 0o600)
	r = o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL())
	if r.code != 0 || strings.Contains(r.uci, "token") {
		t.Errorf("stored token: exit %d\n%s\nuci:\n%s", r.code, r.out, r.uci)
	}
	if got := o.read(t, "etc/config/omniviewplus"); !strings.Contains(got, "omniviewplus.main.token='ovp_dev_Stored1'\n") || strings.Contains(got, tok) {
		t.Errorf("stored token: configuration:\n%s", got)
	}
	noSecret(t, r, tok, "ovp_dev_Stored1")
}

// A script install without a token this script can carry, and without a
// state file, is not enrolled: the install stops before anything changes
// and says where the token is. Only one top-level token: line with a value
// the hub issues counts, read from a regular file.
func TestInstallShOpenWrtTakeoverNeedsAUsableToken(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "config.yaml")
	mustWrite(t, outside, "token: ovp_dev_Outside1\n", 0o600)
	for _, c := range []struct{ name, config string }{
		{"no token", "hub: http://hub.test\n"},
		{"empty", "token: ''\n"},
		{"odd value", "token: a b\n"},
		{"comment", "token: ovp_dev_A # c\n"},
		{"two lines", "token: ovp_dev_A\ntoken: ovp_dev_B\n"},
		{"nested", "agent:\n  token: ovp_dev_A\n"},
		{"enrollment token only", "enroll_token: ovp_enr_A\n"},
		{"symlink", ""},
	} {
		o := legacyRouter(t, c.config)
		if c.name == "symlink" {
			if err := os.Remove(o.path("etc/ovp-agent/config.yaml")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, o.path("etc/ovp-agent/config.yaml")); err != nil {
				t.Skipf("no symlinks: %v", err)
			}
		}
		r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "one of --token or --enroll-token is required") ||
			!strings.Contains(r.out, "token: line of /etc/ovp-agent/config.yaml") {
			t.Errorf("%s: exit %d\n%s", c.name, r.code, r.out)
		}
		if r.cmds != "" || r.uci != "" {
			t.Errorf("%s: commands ran:\n%s%s", c.name, r.cmds, r.uci)
		}
		o.exists(t, "etc/init.d/ovp-agent")
		noSecret(t, r, "ovp_dev_A", "ovp_dev_B", "ovp_enr_A", "ovp_dev_Outside1")
	}
}

// P3-c: --uninstall removes the packages, the feed and its key, and keeps
// the configuration and the device token, as on the other platforms.
func TestInstallShOpenWrtUninstall(t *testing.T) {
	o := installedOpenWrt(t, "opkg", "mipsel_24kc", true)
	// The state a router enrolled with an enrollment token has as well.
	mustWrite(t, o.path("etc/omniviewplus/state.json"), "{}", 0o600)
	mustWrite(t, o.path("etc/omniviewplus/machine-id"), "m", 0o600)
	r := o.install(t, "--uninstall")
	if r.code != 0 {
		t.Fatalf("uninstall: exit %d\n%s", r.code, r.out)
	}
	if !inOrder(r.cmds,
		"init stop",
		"init disable",
		"opkg remove luci-i18n-omniviewplus-zh-cn",
		"opkg remove luci-app-omniviewplus",
		"opkg remove omniviewplus-agent",
		"rpcd reload",
	) {
		t.Errorf("unexpected command sequence:\n%s", r.cmds)
	}
	if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
		t.Errorf("customfeeds.conf = %q", got)
	}
	if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n" {
		t.Errorf("sysupgrade.conf = %q", got)
	}
	for _, p := range []string{"etc/opkg/keys/" + fakeFP, "var/run/ovp-agent", "usr/bin/ovp-agent", "etc/init.d/omniviewplus"} {
		o.gone(t, p)
	}
	for _, p := range []string{"etc/config/omniviewplus", "etc/omniviewplus/state.json", "etc/omniviewplus/machine-id"} {
		o.exists(t, p)
	}
	if got := o.read(t, "etc/config/omniviewplus"); !strings.Contains(got, "omniviewplus.main.token='"+installedToken+"'\n") {
		t.Errorf("the device token was not kept:\n%s", got)
	}
	if !strings.Contains(r.out, "--purge") {
		t.Errorf("the output does not say how to remove the kept files:\n%s", r.out)
	}
	if r.agent != "" {
		t.Errorf("--uninstall ran ovp-agent: %q", r.agent)
	}
}

// opkg removes a package's files but not the directories that held them;
// --uninstall removes those three, when empty, with rmdir: a directory with
// a file in it, or a symlink, stays.
func TestInstallShOpenWrtUninstallEmptyDirs(t *testing.T) {
	o := installedOpenWrt(t, "opkg", "mipsel_24kc", true)
	for _, d := range []string{"usr/share/ovp-agent", "www/luci-static/resources/view/omniviewplus"} {
		if err := os.MkdirAll(o.path(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, o.path("www/luci-static/resources/view/omniviewplus/keep.js"), "x", 0o644)
	if err := os.MkdirAll(o.path("www/luci-static/resources/other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", o.path("www/luci-static/resources/omniviewplus")); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	if r := o.install(t, "--uninstall"); r.code != 0 {
		t.Fatalf("uninstall: exit %d\n%s", r.code, r.out)
	}
	o.gone(t, "usr/share/ovp-agent")
	o.exists(t, "www/luci-static/resources/view/omniviewplus/keep.js")
	if _, err := os.Lstat(o.path("www/luci-static/resources/omniviewplus")); err != nil {
		t.Errorf("the symlink was removed: %v", err)
	}
	o.exists(t, "www/luci-static/resources/other")
}

func TestInstallShOpenWrtUninstallPurge(t *testing.T) {
	o := installedOpenWrt(t, "opkg", "mipsel_24kc", false)
	mustWrite(t, o.path("etc/config/omniviewplus-opkg"), "x", 0o600)
	mustWrite(t, o.path("etc/ovp-agent/state.json"), "{}", 0o600)
	r := o.install(t, "--uninstall", "--purge")
	if r.code != 0 {
		t.Fatalf("uninstall: exit %d\n%s", r.code, r.out)
	}
	for _, p := range []string{"etc/config/omniviewplus", "etc/config/omniviewplus-opkg", "etc/omniviewplus", "etc/ovp-agent",
		"var/run/ovp-agent", "etc/opkg/keys/" + fakeFP} {
		o.gone(t, p)
	}
	o.exists(t, "etc/config")
}

// The optional omniviewplus-agent-clients depends on omniviewplus-agent, so
// --uninstall removes it first: opkg refuses to remove a package another
// one depends on, and apk leaves it installed.
func TestInstallShOpenWrtUninstallClientsPackage(t *testing.T) {
	for _, c := range []struct{ pm, arch string }{{"opkg", "mipsel_24kc"}, {"apk", "riscv64_generic"}} {
		t.Run(c.pm, func(t *testing.T) {
			o := installedOpenWrt(t, c.pm, c.arch, true)
			mustWrite(t, o.path(".pkg/omniviewplus-agent-clients"), "", 0o644)
			r := o.install(t, "--uninstall")
			if r.code != 0 {
				t.Fatalf("uninstall: exit %d\n%s", r.code, r.out)
			}
			remove := "opkg remove "
			if c.pm == "apk" {
				remove = "apk del "
			}
			if !inOrder(r.cmds,
				"init stop",
				remove+"omniviewplus-agent-clients",
				remove+"luci-app-omniviewplus",
				remove+"omniviewplus-agent",
			) {
				t.Errorf("omniviewplus-agent-clients was not removed first:\n%s", r.cmds)
			}
			for _, p := range []string{".pkg/omniviewplus-agent-clients", ".pkg/omniviewplus-agent", "usr/bin/ovp-agent", "usr/share/ovp-agent/install-type"} {
				o.gone(t, p)
			}
			o.exists(t, "etc/config/omniviewplus")
			if r.agent != "" {
				t.Errorf("--uninstall ran ovp-agent: %q", r.agent)
			}
		})
	}
}

func TestInstallShOpenWrtUninstallApk(t *testing.T) {
	o := installedOpenWrt(t, "apk", "riscv64_generic", false)
	r := o.install(t, "--uninstall")
	if r.code != 0 {
		t.Fatalf("uninstall: exit %d\n%s", r.code, r.out)
	}
	if !hasLine(r.cmds, "apk del omniviewplus-agent") || strings.Contains(r.cmds, "apk del luci-app-omniviewplus") {
		t.Errorf("only installed packages are removed:\n%s", r.cmds)
	}
	if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n" {
		t.Errorf("sysupgrade.conf = %q", got)
	}
	o.gone(t, "etc/apk/keys/omniviewplus.pem")
	o.gone(t, "etc/apk/repositories.d/omniviewplus.list")
	o.exists(t, "etc/config/omniviewplus")
}

// Without the package, --uninstall removes the plain binary install as on
// other Linux systems (without running it), and the feed left by an
// earlier package install.
func TestInstallShOpenWrtUninstallBinaryInstall(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	mustWrite(t, o.path("etc/init.d/ovp-agent"), fakeInit("legacy-init"), 0o755)
	mustWrite(t, o.path("usr/bin/ovp-agent"), string(testBinary(t)), 0o755)
	mustWrite(t, o.path("etc/ovp-agent/state.json"), "{}", 0o600)
	mustWrite(t, o.path("usr/bin/ovp-agent.bak"), "old", 0o755)
	mustWrite(t, o.path("usr/bin/ovp-agent.failed"), "old", 0o755)
	mustWrite(t, o.path("usr/bin/ovp-agent-other"), "keep", 0o755)
	mustWrite(t, o.path("etc/opkg/keys/"+fakeFP), testUsignPub, 0o644)
	mustWrite(t, o.path("etc/opkg/customfeeds.conf"), "src/gz other http://x\n# omniviewplus key "+fakeFP+"\nsrc/gz omniviewplus http://f/24.10/x\n", 0o644)
	mustWrite(t, o.path("etc/sysupgrade.conf"), "/etc/foo\n/etc/opkg/keys/"+fakeFP+"\n", 0o644)

	r := o.install(t, "--uninstall")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if r.agent != "" {
		t.Errorf("--uninstall ran the installed binary: %q", r.agent)
	}
	if strings.TrimSpace(r.cmds) != "legacy-init stop\nlegacy-init disable" {
		t.Errorf("calls:\n%s", r.cmds)
	}
	for _, p := range []string{"etc/init.d/ovp-agent", "usr/bin/ovp-agent", "usr/bin/ovp-agent.bak", "usr/bin/ovp-agent.failed", "etc/opkg/keys/" + fakeFP} {
		o.gone(t, p)
	}
	o.exists(t, "usr/bin/ovp-agent-other")
	if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
		t.Errorf("customfeeds.conf = %q", got)
	}
	if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n" {
		t.Errorf("sysupgrade.conf = %q", got)
	}
	o.exists(t, "etc/ovp-agent/state.json")

	if r := o.install(t, "--uninstall", "--purge"); r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	o.gone(t, "etc/ovp-agent")
}

func TestInstallShOpenWrtUninstallDryRun(t *testing.T) {
	o := installedOpenWrt(t, "opkg", "mipsel_24kc", false)
	r := o.install(t, "--uninstall", "--purge", "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{"[dry-run] stop the omniviewplus service and remove its packages with opkg",
		"[dry-run] remove the OmniViewPlus feed and its key", "[dry-run] --purge: remove /etc/config/omniviewplus"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	if r.cmds != "" {
		t.Errorf("dry-run ran commands:\n%s", r.cmds)
	}
	o.exists(t, "etc/config/omniviewplus")
}

// --purge goes with --uninstall, and only OpenWrt keeps its configuration
// where the script can remove it without walking the service user's files.
func TestInstallShPurgeArguments(t *testing.T) {
	r := runInstallSh(t, "", "--hub", "https://x.example", "--token", "t", "--purge")
	if r.code == 0 || !strings.Contains(r.out, "--purge goes with --uninstall") {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
	sh := lookSh(t)
	root := t.TempDir()
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script, "--uninstall", "--purge")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "--purge is only supported on OpenWrt") {
		t.Errorf("err = %v\n%s", err, out)
	}
}

func TestInstallShRejectsBadFeedURL(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	for url, want := range map[string]string{
		"ftp://x":            "--feed-url must start with https://",
		"http://x/openwrt":   "--feed-url must start with https://",
		"https://x/a b":      "--feed-url may only hold",
		"https://x/\nsrc/gz": "--feed-url may only hold",
	} {
		// Without the test hook, http is refused (m1).
		r := o.run(t, render(installSh, ""), []string{"OVP_TEST_FEED_HTTP="}, "--hub", "http://hub.test:4399", "--token", "t", "--feed-url", url)
		if r.code == 0 || !strings.Contains(r.out, "ovp-install: error: "+want) || r.cmds != "" {
			t.Errorf("%q: exit %d\n%s", url, r.code, r.out)
		}
	}
}

// P3-r: no user name or password in the hub address, on any system; it is
// not echoed. On OpenWrt the init script refuses any "@", so the feed path
// does too.
func TestInstallShRejectsHubUserInfo(t *testing.T) {
	for _, hub := range []string{"https://user@hub.example", "https://user:s3cret@hub.example:4399/x"} {
		r := runInstallSh(t, "", "--hub", hub, "--token", "t", "--dry-run")
		if r.code == 0 || !strings.Contains(r.out, "--hub must not contain a user name or password") || strings.Contains(r.out, "s3cret") {
			t.Errorf("%s: exit %d\n%s", hub, r.code, r.out)
		}
	}
	r := runInstallSh(t, "", "--hub", "https://hub.example/a@b", "--token", "t", "--dry-run")
	if r.code != 0 {
		t.Errorf("an @ in the path is not user info: exit %d\n%s", r.code, r.out)
	}
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	r2 := o.install(t, "--hub", "https://hub.example/a@b", "--token", "t", "--feed-url", o.feedURL())
	if r2.code == 0 || !strings.Contains(r2.out, `--hub must not contain "@" on OpenWrt`) {
		t.Errorf("exit %d\n%s", r2.code, r2.out)
	}
}

// takeoverRouter is a router with a script install: its init script, which
// logs its calls and says it is enabled, the old binary (the fake agent,
// which must never run), and its state and configuration.
func takeoverRouter(t *testing.T, pm, arch string) *fakeOpenWrt {
	t.Helper()
	o := newFakeOpenWrt(t, pm, arch, true)
	mustWrite(t, o.path("etc/init.d/ovp-agent"), fakeInit("legacy-init"), 0o755)
	mustWrite(t, o.path("usr/bin/ovp-agent"), string(testBinary(t)), 0o755)
	mustWrite(t, o.path("etc/ovp-agent/state.json"), `{"device_id":"d1"}`, 0o600)
	mustWrite(t, o.path("etc/ovp-agent/machine-id"), "m1", 0o600)
	mustWrite(t, o.path("etc/ovp-agent/config.yaml"), "hub: http://hub.test\n", 0o600)
	return o
}

// I-1: the takeover waits until the package manager has confirmed it can
// install the agent; if it cannot, nothing of the script install changes.
func TestInstallShOpenWrtTakeoverWaitsForThePackageManager(t *testing.T) {
	for _, pm := range []string{"opkg", "apk"} {
		arch := map[string]string{"opkg": "mipsel_24kc", "apk": "riscv64_generic"}[pm]
		o := takeoverRouter(t, pm, arch)
		r := o.run(t, render(installSh, ""), []string{"OVP_FAKE_SIM_FAIL=omniviewplus-agent"},
			"--hub", "http://hub.test", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, pm+" cannot install omniviewplus-agent from") || !strings.Contains(r.out, "--feed-url was given") {
			t.Fatalf("%s: exit %d\n%s", pm, r.code, r.out)
		}
		if strings.Contains(r.cmds, "legacy-init") || r.agent != "" {
			t.Errorf("%s: the script install was touched:\n%s%s", pm, r.cmds, r.agent)
		}
		for _, p := range []string{"etc/init.d/ovp-agent", "usr/bin/ovp-agent", "etc/ovp-agent/config.yaml"} {
			o.exists(t, p)
		}
		o.gone(t, "etc/omniviewplus/state.json")
		o.gone(t, "etc/apk/keys/omniviewplus.pem")
		o.gone(t, "etc/opkg/keys/"+fakeFP)
		if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n" {
			t.Errorf("%s: sysupgrade.conf = %q", pm, got)
		}
	}
}

// I-1: when the package install itself fails after the takeover, the
// script install is put back as it was and started again.
func TestInstallShOpenWrtTakeoverRollsBack(t *testing.T) {
	for _, pm := range []string{"opkg", "apk"} {
		arch := map[string]string{"opkg": "mipsel_24kc", "apk": "riscv64_generic"}[pm]
		o := takeoverRouter(t, pm, arch)
		bin := o.read(t, "usr/bin/ovp-agent")
		r := o.run(t, render(installSh, ""), []string{"OVP_FAKE_PM_FAIL=omniviewplus-agent"},
			"--hub", "http://hub.test", "--token", "ovp_dev_Rollback1", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "the script install (/etc/init.d/ovp-agent) was put back as it was") {
			t.Fatalf("%s: exit %d\n%s", pm, r.code, r.out)
		}
		if !inOrder(r.cmds, "legacy-init stop", "legacy-init disable", "legacy-init enable", "legacy-init start") {
			t.Errorf("%s: the old service was not started again:\n%s", pm, r.cmds)
		}
		if r.agent != "" {
			t.Errorf("%s: the old binary was run: %q", pm, r.agent)
		}
		if got := o.read(t, "usr/bin/ovp-agent"); got != bin {
			t.Errorf("%s: the old binary was not put back", pm)
		}
		if got := o.read(t, "etc/init.d/ovp-agent"); got != fakeInit("legacy-init") {
			t.Errorf("%s: /etc/init.d/ovp-agent = %q", pm, got)
		}
		if got := o.read(t, "etc/ovp-agent/config.yaml"); got != "hub: http://hub.test\n" {
			t.Errorf("%s: config.yaml = %q", pm, got)
		}
		o.gone(t, "etc/ovp-agent/config.yaml.replaced-by-package")
		o.gone(t, "etc/omniviewplus/state.json")
		o.gone(t, "etc/omniviewplus/machine-id")
		o.gone(t, "etc/apk/repositories.d/omniviewplus.list")
		if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n" {
			t.Errorf("%s: sysupgrade.conf = %q", pm, got)
		}
		noSecret(t, r, "ovp_dev_Rollback1")
	}

	// A half-installed package is not overwritten; the output says what to do.
	o := takeoverRouter(t, "opkg", "mipsel_24kc")
	r := o.run(t, render(installSh, ""), []string{"OVP_FAKE_PM_PARTIAL=omniviewplus-agent"},
		"--hub", "http://hub.test", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "partly installed") || !strings.Contains(r.out, "install.sh --no-feed") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if got := o.read(t, "usr/bin/ovp-agent"); got != "pkg-binary\n" {
		t.Errorf("the package's binary was replaced: %q", got)
	}
}

// LuCI packages that cannot be installed do not stop the agent's install.
func TestInstallShOpenWrtSkipsLuCIItCannotInstall(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", true)
	r := o.run(t, render(installSh, ""), []string{"OVP_FAKE_SIM_FAIL=luci-app-omniviewplus"},
		"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code != 0 || !strings.Contains(r.out, "installing the agent without its LuCI page") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if !hasLine(r.cmds, "opkg install omniviewplus-agent") || strings.Contains(r.cmds, "opkg install luci") {
		t.Errorf("calls:\n%s", r.cmds)
	}
}

// m2: a feed that cannot be reached is told apart from one without
// packages for this router; with --feed-url either one stops the script.
func TestInstallShOpenWrtFeedFailures(t *testing.T) {
	hub, _ := agentHub(t)
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	delete(o.feedFiles, "/openwrt/omniviewplus-usign.pub")
	r := o.run(t, o.defaultFeed(t, render(installSh, "")), nil, "--hub", hub.URL, "--token", "t")
	if r.code != 0 || !strings.Contains(r.out, "the feed cannot be reached, or it is broken") ||
		strings.Contains(r.out, "has no packages") || !strings.Contains(r.agent, argv("install", "--hub", hub.URL)) {
		t.Errorf("default feed unreachable: exit %d\n%s", r.code, r.out)
	}
	r = o.install(t, "--hub", hub.URL, "--token", "t", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "the feed cannot be reached") || !strings.Contains(r.out, "--feed-url was given") || r.agent != "" {
		t.Errorf("--feed-url unreachable: exit %d\n%s", r.code, r.out)
	}

	o = newFakeOpenWrt(t, "opkg", "aarch64_cortex-a72", false)
	r = o.install(t, "--hub", hub.URL, "--token", "t", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "the feed has no packages for aarch64_cortex-a72") || r.agent != "" {
		t.Errorf("--feed-url without packages: exit %d\n%s", r.code, r.out)
	}
}

// m6: apk set to accept unsigned packages would make the pin worthless.
func TestInstallShOpenWrtRefusesUntrustedApk(t *testing.T) {
	o := newFakeOpenWrt(t, "apk", "riscv64_generic", false)
	mustWrite(t, o.path("etc/apk/config"), "interactive\nallow-untrusted\n", 0o644)
	r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "allow-untrusted or keys-dir line") || strings.Contains(r.cmds, "apk add") {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
	if err := os.Remove(o.path("etc/apk/config")); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(t.TempDir(), "apk.conf")
	mustWrite(t, conf, "allow-untrusted\n", 0o644)
	r = o.run(t, render(installSh, ""), []string{"APK_CONFIG=" + conf}, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code == 0 || !strings.Contains(r.out, "allow-untrusted or keys-dir line") {
		t.Errorf("APK_CONFIG: exit %d\n%s", r.code, r.out)
	}
}

// m3: variables the caller exported under the names the script uses
// itself never carry a token to the commands it runs.
func TestInstallShOpenWrtIgnoresExportedInternals(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	r := o.run(t, render(installSh, ""), []string{"TOKEN=x", "ENROLL=y", "batch=z", "b=1", "PM=apk", "ROOT=/"},
		"--hub", "http://hub.test", "--token", "ovp_dev_Exported1", "--enroll-token", "ovp_enr_Exported2", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	noSecret(t, r, "ovp_dev_Exported1", "ovp_enr_Exported2")
	for _, v := range []string{"TOKEN=", "ENROLL=", "batch=", "\nb=", "\nPM=", "\nROOT="} {
		if strings.Contains("\n"+r.env, "\n"+strings.TrimPrefix(v, "\n")) {
			t.Errorf("%s reached the environment of the commands", v)
		}
	}
}

// The unset line at the top must name every variable the script sets.
func TestInstallShUnsetsItsVariables(t *testing.T) {
	m := regexp.MustCompile(`\nunset ((?:[^\n\\]|\\\n)*)\n`).FindStringSubmatch(installSh)
	if m == nil {
		t.Fatal("no unset line")
	}
	unset := map[string]bool{}
	for _, w := range strings.Fields(strings.ReplaceAll(m[1], "\\\n", " ")) {
		unset[w] = true
	}
	assigned := regexp.MustCompile(`(?m)^[ \t]*(?:for ([A-Za-z_][A-Za-z0-9_]*) in |([A-Za-z_][A-Za-z0-9_]*)=)`)
	for _, a := range assigned.FindAllStringSubmatch(installSh, -1) {
		name := a[1] + a[2]
		if strings.HasPrefix(name, "OVP_") || name == "LC_ALL" || unset[name] {
			continue
		}
		t.Errorf("%s is set but not in the unset line", name)
	}
}

// Symlinks are never followed by --purge or by the takeover (m5).
func TestInstallShOpenWrtSymlinks(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret")
	mustWrite(t, secret, "secret", 0o600)

	o := installedOpenWrt(t, "opkg", "mipsel_24kc", false)
	if err := os.Remove(o.path("etc/config/omniviewplus")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, o.path("etc/config/omniviewplus")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(o.path("etc/omniviewplus")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, o.path("etc/omniviewplus")); err != nil {
		t.Fatal(err)
	}
	r := o.install(t, "--uninstall", "--purge")
	if r.code == 0 || !strings.Contains(r.out, "symlink") {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
	o.gone(t, "etc/config/omniviewplus")
	if b, err := os.ReadFile(secret); err != nil || string(b) != "secret" {
		t.Errorf("the symlink target was changed: %q, %v", b, err)
	}

	o = takeoverRouter(t, "opkg", "mipsel_24kc")
	if err := os.Remove(o.path("etc/ovp-agent/state.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, o.path("etc/ovp-agent/state.json")); err != nil {
		t.Fatal(err)
	}
	r = o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	o.gone(t, "etc/omniviewplus/state.json")
	if got := o.read(t, "etc/omniviewplus/machine-id"); got != "m1" {
		t.Errorf("machine-id = %q", got)
	}
}

// legacyInitScript is a script install's init script that logs its calls
// and keeps the service's state: "stop" stops it, "start" starts it again
// (unless OVP_FAKE_LEGACY_NOSTART is set or config.yaml is missing),
// "running" tells. Called with the
// verb killOn, it sends SIGTERM to install.sh, as a Ctrl-C would.
func legacyInitScript(killOn string) string {
	return `#!/bin/sh
printf 'legacy-init %s\n' "$*" >>"$OVP_FAKE_CMDS"
st="$OVP_TEST_ROOT/.legacy-stopped"
case "$1" in
  stop) : >"$st" ;;
  # Like the old agent, the service needs its config.yaml to keep running.
  start) [ -n "${OVP_FAKE_LEGACY_NOSTART:-}" ] || [ ! -f "$OVP_TEST_ROOT/etc/ovp-agent/config.yaml" ] || rm -f "$st" ;;
  running) [ ! -f "$st" ] || exit 1 ;;
esac
if [ "$1" = "` + killOn + `" ]; then kill -TERM $PPID; sleep 1; fi
exit 0
`
}

// failingMv returns a PATH directory whose mv fails when its arguments
// contain match, and otherwise runs the real mv.
func failingMv(t *testing.T, match string) string {
	t.Helper()
	real, err := exec.LookPath("mv")
	if err != nil {
		t.Skip("no mv")
	}
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "mv"), "#!/bin/sh\ncase \"$*\" in *"+match+"*) echo 'mv: failed' >&2; exit 1 ;; esac\nexec "+real+" \"$@\"\n", 0o755)
	return dir
}

// assertPutBack checks that a takeover that did not finish left the script
// install as it was, its service running again, and no trace of the feed.
func assertPutBack(t *testing.T, o *fakeOpenWrt, r owRun, what string) {
	t.Helper()
	if r.code == 0 || !strings.Contains(r.out, "the script install (/etc/init.d/ovp-agent) was put back as it was") {
		t.Fatalf("%s: exit %d\n%s", what, r.code, r.out)
	}
	if !inOrder(r.cmds, "legacy-init stop", "legacy-init enable", "legacy-init start", "legacy-init running") {
		t.Errorf("%s: the stopped service was not started again:\n%s", what, r.cmds)
	}
	o.gone(t, ".legacy-stopped")
	if r.agent != "" {
		t.Errorf("%s: the old binary was run: %q", what, r.agent)
	}
	for _, p := range []string{"etc/init.d/ovp-agent", "usr/bin/ovp-agent", "etc/ovp-agent/config.yaml"} {
		o.exists(t, p)
	}
	for _, p := range []string{"etc/ovp-agent/config.yaml.replaced-by-package", "etc/omniviewplus/state.json",
		"etc/omniviewplus/state.json.new", "etc/omniviewplus/machine-id", "etc/opkg/keys/" + fakeFP} {
		o.gone(t, p)
	}
	if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
		t.Errorf("%s: customfeeds.conf = %q", what, got)
	}
}

// RR-1: a signal while the old service is being stopped or disabled, or an
// init script that cannot be moved aside, still ends with the old service
// enabled and running again.
func TestInstallShOpenWrtTakeoverInterrupted(t *testing.T) {
	for _, verb := range []string{"stop", "disable"} {
		o := takeoverRouter(t, "opkg", "mipsel_24kc")
		mustWrite(t, o.path("etc/init.d/ovp-agent"), legacyInitScript(verb), 0o755)
		r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		assertPutBack(t, o, r, "signal during "+verb)
	}

	o := takeoverRouter(t, "opkg", "mipsel_24kc")
	mustWrite(t, o.path("etc/init.d/ovp-agent"), legacyInitScript(""), 0o755)
	bin := failingMv(t, "etc/init.d/ovp-agent")
	r := o.run(t, render(installSh, ""), []string{"PATH=" + bin + string(os.PathListSeparator) + o.bin + string(os.PathListSeparator) + os.Getenv("PATH")},
		"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if !strings.Contains(r.out, "could not move") {
		t.Errorf("the failing mv was not reached:\n%s", r.out)
	}
	assertPutBack(t, o, r, "failed mv of the init script")

	// m10: a copy of the state that stops half way leaves no stray file.
	o = takeoverRouter(t, "opkg", "mipsel_24kc")
	mustWrite(t, o.path("etc/init.d/ovp-agent"), legacyInitScript(""), 0o755)
	bin = failingMv(t, "state.json.new")
	r = o.run(t, render(installSh, ""), []string{"PATH=" + bin + string(os.PathListSeparator) + o.bin + string(os.PathListSeparator) + os.Getenv("PATH")},
		"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	assertPutBack(t, o, r, "failed mv of state.json")
}

// RR-1: "put back as it was" is said only when the old service runs again.
func TestInstallShOpenWrtRollbackChecksTheService(t *testing.T) {
	o := takeoverRouter(t, "opkg", "mipsel_24kc")
	mustWrite(t, o.path("etc/init.d/ovp-agent"), legacyInitScript(""), 0o755)
	r := o.run(t, render(installSh, ""), []string{"OVP_FAKE_PM_FAIL=omniviewplus-agent", "OVP_FAKE_LEGACY_NOSTART=1"},
		"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code == 0 || strings.Contains(r.out, "put back as it was") || !strings.Contains(r.out, "could not be put back completely") ||
		!strings.Contains(r.out, "install.sh --no-feed") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
}

// m9: the rollback restores config.yaml's mode, and the binary keeps its
// owner and mode even when $TMP is on another file system.
func TestInstallShOpenWrtRollbackKeepsModes(t *testing.T) {
	o := takeoverRouter(t, "opkg", "mipsel_24kc")
	mustWrite(t, o.path("etc/ovp-agent/config.yaml"), "hub: http://hub.test\n", 0o640)
	mustWrite(t, o.path("etc/init.d/ovp-agent"), legacyInitScript(""), 0o700)
	if err := os.Chmod(o.path("usr/bin/ovp-agent"), 0o750); err != nil {
		t.Fatal(err)
	}
	env := []string{"OVP_FAKE_PM_FAIL=omniviewplus-agent"}
	root := os.Geteuid() == 0
	if root {
		if err := os.Chown(o.path("usr/bin/ovp-agent"), 1000, 1000); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat("/dev/shm"); err == nil && info.IsDir() {
			shm, err := os.MkdirTemp("/dev/shm", "ovp-test")
			if err == nil {
				t.Cleanup(func() { os.RemoveAll(shm) })
				env = append(env, "TMPDIR="+shm)
			}
		}
	}
	r := o.run(t, render(installSh, ""), env, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	assertPutBack(t, o, r, "modes")
	for rel, want := range map[string]os.FileMode{"etc/ovp-agent/config.yaml": 0o640, "etc/init.d/ovp-agent": 0o700, "usr/bin/ovp-agent": 0o750} {
		if m := o.mode(t, rel); m != want {
			t.Errorf("%s has mode %v, want %v", rel, m, want)
		}
	}
	if root {
		if owner := fileOwner(o.path("usr/bin/ovp-agent")); !strings.HasPrefix(owner, "uid=1000 ") {
			t.Errorf("the binary: %s, want uid 1000", owner)
		}
	}
}

// m10: a run that stops after it added the feed, before the package's
// agent is installed, removes the feed again.
func TestInstallShOpenWrtStoppedRunDropsTheFeed(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	r := o.run(t, render(installSh, ""), []string{"OVP_FAKE_PM_KILL=update"}, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	if r.code == 0 {
		t.Fatalf("exit 0\n%s", r.out)
	}
	if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
		t.Errorf("customfeeds.conf = %q", got)
	}
	o.gone(t, "etc/opkg/keys/"+fakeFP)
	if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n" {
		t.Errorf("sysupgrade.conf = %q", got)
	}
}

// m11: a dry run that fails for lack of flash says so and how to go on.
func TestInstallShOpenWrtNotEnoughFlash(t *testing.T) {
	o := takeoverRouter(t, "opkg", "mipsel_24kc")
	r := o.run(t, render(installSh, ""), []string{"OVP_FAKE_SIM_NOSPACE=1"}, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
	for _, want := range []string{"not enough free flash for omniviewplus-agent while the script install's binary is still in place",
		"install.sh --uninstall", "--no-feed"} {
		if r.code == 0 || !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q (exit %d):\n%s", want, r.code, r.out)
		}
	}
	if strings.Contains(r.cmds, "legacy-init") {
		t.Errorf("the script install was touched:\n%s", r.cmds)
	}

	hub, _ := agentHub(t)
	o = newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	r = o.run(t, o.defaultFeed(t, render(installSh, "")), []string{"OVP_FAKE_SIM_NOSPACE=1"}, "--hub", hub.URL, "--token", "t")
	if r.code != 0 || !strings.Contains(r.out, "not enough free flash for omniviewplus-agent (about 11 MB)") ||
		!strings.Contains(r.agent, argv("install", "--hub", hub.URL)) {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
}

// m6': package manager settings that turn the signature check off, or
// replace what it trusts, are refused; check_signature counts in any
// opkg configuration file.
func TestInstallShOpenWrtPackageManagerSettings(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
	mustWrite(t, o.path("etc/opkg.conf"), "dest root /\n", 0o644)
	mustWrite(t, o.path("etc/opkg/zz.conf"), "option check_signature\n", 0o644)
	if r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL()); r.code != 0 {
		t.Errorf("check_signature in /etc/opkg/zz.conf: exit %d\n%s", r.code, r.out)
	}
	for file, line := range map[string]string{"etc/opkg/x.conf": "option force_checksum 1", "etc/opkg.conf": "option verify_program /bin/true"} {
		o := newFakeOpenWrt(t, "opkg", "mipsel_24kc", false)
		mustWrite(t, o.path(file), line+"\n", 0o644)
		if file != "etc/opkg.conf" {
			mustWrite(t, o.path("etc/opkg.conf"), "option check_signature\n", 0o644)
		} else {
			mustWrite(t, o.path(file), "option check_signature\n"+line+"\n", 0o644)
		}
		r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "set to skip or replace the package checks") || r.cmds != "" {
			t.Errorf("%s %q: exit %d\n%s", file, line, r.code, r.out)
		}
	}
	for file, line := range map[string]string{"lib/apk/config": "allow-untrusted", "etc/apk/config": "keys-dir /tmp/k"} {
		o := newFakeOpenWrt(t, "apk", "riscv64_generic", false)
		mustWrite(t, o.path(file), line+"\n", 0o644)
		r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		if r.code == 0 || !strings.Contains(r.out, "allow-untrusted or keys-dir line") || strings.Contains(r.cmds, "apk add") {
			t.Errorf("%s %q: exit %d\n%s", file, line, r.code, r.out)
		}
	}
}

// RR-2: a second signal while the rollback runs (an impatient second
// Ctrl-C) does not cut it short: the old service ends up enabled and
// running, the feed and its key are gone, the temporary directory is
// removed and the outcome is reported.
func TestInstallShOpenWrtRollbackIgnoresASecondSignal(t *testing.T) {
	for _, second := range []string{"enable", "start", "running"} {
		o := takeoverRouter(t, "opkg", "mipsel_24kc")
		script := `#!/bin/sh
printf 'legacy-init %s\n' "$*" >>"$OVP_FAKE_CMDS"
st="$OVP_TEST_ROOT/.legacy-stopped"
dis="$OVP_TEST_ROOT/.legacy-disabled"
case "$1" in
  stop) : >"$st"; : >"$OVP_TEST_ROOT/.first"; kill -TERM $PPID; sleep 1 ;;
  disable) : >"$dis" ;;
  enable) rm -f "$dis" ;;
  enabled) [ ! -f "$dis" ] || exit 1 ;;
  start) rm -f "$st" ;;
  running) [ ! -f "$st" ] || exit 1 ;;
esac
# The second signal, once the rollback runs (after the first one).
if [ "$1" = ` + second + ` ] && [ -f "$OVP_TEST_ROOT/.first" ] && [ ! -f "$OVP_TEST_ROOT/.second" ]; then
  : >"$OVP_TEST_ROOT/.second"
  kill -TERM $PPID
  sleep 1
fi
exit 0
`
		mustWrite(t, o.path("etc/init.d/ovp-agent"), script, 0o755)
		tmp := t.TempDir()
		r := o.run(t, render(installSh, ""), []string{"TMPDIR=" + tmp}, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
		what := "second signal during " + second
		o.exists(t, ".second")
		if r.code != 1 || !strings.Contains(r.out, "the script install (/etc/init.d/ovp-agent) was put back as it was") {
			t.Fatalf("%s: exit %d\n%s\ncalls:\n%s", what, r.code, r.out, r.cmds)
		}
		if !inOrder(r.cmds, "legacy-init stop", "legacy-init enable", "legacy-init start", "legacy-init running") {
			t.Errorf("%s: calls:\n%s", what, r.cmds)
		}
		o.gone(t, ".legacy-stopped")  // running
		o.gone(t, ".legacy-disabled") // enabled
		for _, p := range []string{"etc/init.d/ovp-agent", "usr/bin/ovp-agent", "etc/ovp-agent/config.yaml"} {
			o.exists(t, p)
		}
		o.gone(t, "etc/opkg/keys/"+fakeFP)
		if got := o.read(t, "etc/opkg/customfeeds.conf"); got != "src/gz other http://x\n" {
			t.Errorf("%s: customfeeds.conf = %q", what, got)
		}
		if got := o.read(t, "etc/sysupgrade.conf"); got != "/etc/foo\n" {
			t.Errorf("%s: sysupgrade.conf = %q", what, got)
		}
		if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
			t.Errorf("%s: the temporary directory is left: %v", what, entries)
		}
	}
}
