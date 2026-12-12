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
case "$1" in
  update) ;;
  install) shift; for p in "$@"; do pkg_add "$p"; done ;;
  remove) pkg_del "$2" ;;
  list-installed) [ ! -f "$R/.pkg/$2" ] || echo "$2 - 9.9.9-r1" ;;
  *) exit 1 ;;
esac
exit 0
`
	fakeApkSh = "#!/bin/sh\n" + fakePkgFns + `log_call apk "$@"
case "$1" in
  --print-arch) echo "$OVP_FAKE_ARCH" ;;
  update) ;;
  add) shift; for p in "$@"; do pkg_add "$p"; done ;;
  del) pkg_del "$2" ;;
  info) [ "$2" = -e ] && [ -f "$R/.pkg/$3" ] || exit 1 ;;
  *) exit 1 ;;
esac
exit 0
`
	// "get" answers from the last "set" line that "uci batch" read.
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
case "$1" in
  batch) { echo '== batch'; cat; } >>"$OVP_FAKE_UCI" ;;
  get) sed -n "s/^set $2=//p" "$OVP_FAKE_UCI" | tail -n 1 | sed "s/^'//; s/'\$//; s/'\\\\''/'/g" ;;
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
	dir := t.TempDir()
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
	}
	return o
}

func (o *fakeOpenWrt) feedURL() string { return o.feed.URL + "/openwrt" }

// pinned drops the test hooks that trust the feed keys, so that the pins in
// the script decide.
func (o *fakeOpenWrt) pinned() {
	var env []string
	for _, e := range o.env {
		if !strings.HasPrefix(e, "OVP_TEST_FEED_") {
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
		"opkg install omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn",
		cfg+"batch",
		cfg+"get omniviewplus.main.hub",
		cfg+"get omniviewplus.main.enabled",
		"init enable",
		"init restart",
	) {
		t.Errorf("unexpected command sequence:\n%s", r.cmds)
	}
	wantBatch := "== batch\n" +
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
	if !inOrder(r.cmds, "apk --print-arch", "apk update", "apk add omniviewplus-agent", cfg+"batch", "init enable", "init restart") {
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

func TestInstallShOpenWrtFallsBackToBinary(t *testing.T) {
	o := newFakeOpenWrt(t, "opkg", "aarch64_cortex-a72", false) // the feed has nothing for it
	hub, _ := agentHub(t)
	r := o.install(t, "--hub", hub.URL, "--token", "tok-123", "--feed-url", o.feedURL())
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
		r := o.install(t, "--hub", hub.URL, "--token", "t")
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
		r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL())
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
		if r.code != 0 || !hasLine(r.cmds, "opkg install omniviewplus-agent") || strings.Contains(r.out, "WARNING") {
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

// P3-s: the release binary cannot run on ARMv7 without an FPU or on x86
// without SSE2.
func TestInstallShOpenWrtUnsupportedTargets(t *testing.T) {
	for _, arch := range []string{"arm_cortex-a9", "arm_cortex-a7", "i386_pentium-mmx"} {
		o := newFakeOpenWrt(t, "opkg", arch, false)
		for _, args := range [][]string{nil, {"--no-feed"}} {
			r := o.install(t, append([]string{"--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL()}, args...)...)
			if r.code == 0 || !strings.Contains(r.out, "ovp-agent cannot run on this router's CPU ("+arch+")") || r.cmds != "" || r.agent != "" {
				t.Errorf("%s %q: exit %d\n%s", arch, args, r.code, r.out)
			}
		}
	}
	for _, arch := range []string{"arm_cortex-a9_vfpv3-d16", "arm_cortex-a7_neon-vfpv4", "i386_pentium4"} {
		o := newFakeOpenWrt(t, "opkg", arch, false)
		r := o.install(t, "--hub", "http://hub.test", "--token", "t", "--feed-url", o.feedURL(), "--dry-run")
		if r.code != 0 || strings.Contains(r.out, "cannot run") {
			t.Errorf("%s: exit %d\n%s", arch, r.code, r.out)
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
	mustWrite(t, o.path("etc/ovp-agent/config.yaml"), "hub: http://hub.test\n", 0o600)

	r := o.install(t, "--hub", "http://hub.test", "--feed-url", o.feedURL())
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if r.agent != "" {
		t.Errorf("the old binary was run: %q", r.agent)
	}
	if !inOrder(r.cmds, "legacy-init stop", "legacy-init disable", "opkg install omniviewplus-agent", "init restart") {
		t.Errorf("the old service was not removed first:\n%s", r.cmds)
	}
	o.gone(t, "etc/init.d/ovp-agent")
	o.gone(t, "usr/bin/ovp-agent.bak")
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
}

// installed returns a router with the packages installed from the feed and
// the files the agent makes at run time.
func installedOpenWrt(t *testing.T, pm, arch string, luci bool) *fakeOpenWrt {
	t.Helper()
	o := newFakeOpenWrt(t, pm, arch, luci)
	if r := o.install(t, "--hub", "http://hub.test:4399", "--token", "t", "--feed-url", o.feedURL()); r.code != 0 {
		t.Fatalf("install: exit %d\n%s", r.code, r.out)
	}
	mustWrite(t, o.path("etc/omniviewplus/state.json"), "{}", 0o600)
	mustWrite(t, o.path("etc/omniviewplus/machine-id"), "m", 0o600)
	mustWrite(t, o.path("var/run/ovp-agent/status.json"), "{}", 0o644)
	mustWrite(t, o.path("var/run/ovp-agent/credentials.yaml"), "token: 't'\n", 0o600)
	return o
}

// P3-c: --uninstall removes the packages, the feed and its key, and keeps
// the configuration and the device token, as on the other platforms.
func TestInstallShOpenWrtUninstall(t *testing.T) {
	o := installedOpenWrt(t, "opkg", "mipsel_24kc", true)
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
	if !strings.Contains(r.out, "--purge") {
		t.Errorf("the output does not say how to remove the kept files:\n%s", r.out)
	}
	if r.agent != "" {
		t.Errorf("--uninstall ran ovp-agent: %q", r.agent)
	}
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
	for _, p := range []string{"etc/init.d/ovp-agent", "usr/bin/ovp-agent", "etc/opkg/keys/" + fakeFP} {
		o.gone(t, p)
	}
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
		"ftp://x":           "--feed-url must start with http:// or https://",
		"http://x/a b":      "--feed-url may only hold",
		"http://x/\nsrc/gz": "--feed-url may only hold",
	} {
		r := o.install(t, "--hub", "http://hub.test:4399", "--token", "t", "--feed-url", url)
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
