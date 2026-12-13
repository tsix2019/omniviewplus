package proxmox

// Tests of omniviewplus-lxc.sh (decision P3-m). The key and layout checks are
// pure Go and run everywhere. The script itself runs only where it would
// run: Linux with bash, curl and an OpenSSL that verifies Ed25519. It is
// sourced with OVP_PROXMOX_LIB=1 and its main is called against fake GitHub
// servers (TLS, trusted through CURL_CA_BUNDLE) and fake pct, pveam, pvesh
// and pvesm on PATH. Nothing here uses the network or a Proxmox VE host.
//
// OVP_TEST_OPENSSL=ed25519 (set by CI on Linux) makes missing prerequisites
// fail the test instead of skipping it.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

const (
	scriptFile = "omniviewplus-lxc.sh"
	installHub = "../../deploy/install-hub.sh"

	keyBegin = "# BEGIN OVP RELEASE KEY"
	keyEnd   = "# END OVP RELEASE KEY"

	msgKeyNotSet  = "release key not set"
	msgVerified   = "verified SHA256SUMS.sig with the release key"
	msgMismatch   = "SHA256SUMS.sig does not match SHA256SUMS: refusing to install"
	msgBadSigFile = "SHA256SUMS.sig is not a base64 Ed25519 signature: refusing to install"
	msgNoEd25519  = "this openssl cannot verify Ed25519 signatures"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// spkiPEM returns the SubjectPublicKeyInfo PEM of pub without the final
// newline, as the script holds it.
func spkiPEM(t *testing.T, pub ed25519.PublicKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), "\n")
}

// scriptValue returns the single-quoted value assigned to name at the start
// of a line of script.
func scriptValue(t *testing.T, script, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(script, "\n"+name+"='")
	if !ok {
		t.Fatalf("the script does not assign %s", name)
	}
	v, _, ok := strings.Cut(rest, "'")
	if !ok {
		t.Fatalf("unterminated value of %s", name)
	}
	return v
}

// keyBlock returns the lines between the key markers.
func keyBlock(t *testing.T, script string) string {
	t.Helper()
	_, rest, ok := strings.Cut(script, "\n"+keyBegin+"\n")
	if !ok {
		t.Fatalf("the script lacks the line %q", keyBegin)
	}
	block, _, ok := strings.Cut(rest, "\n"+keyEnd+"\n")
	if !ok {
		t.Fatalf("the script lacks the line %q after %q", keyEnd, keyBegin)
	}
	return block
}

// The key between the markers is internal/ghrelease/pubkey.go's, the same
// as in deploy/install-hub.sh: the release process updates all three.
func TestReleaseKeyMatchesPubkeyGo(t *testing.T) {
	script := read(t, scriptFile)
	raw, err := base64.StdEncoding.DecodeString(ghrelease.PublicKeyBase64)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := keyBlock(t, script), "RELEASE_KEY_PEM='"+spkiPEM(t, raw)+"'"; got != want {
		t.Errorf("the key block of %s is\n%s\nwant (from internal/ghrelease/pubkey.go; see relsign pem)\n%s", scriptFile, got, want)
	}
	if got, want := scriptValue(t, script, "PLACEHOLDER_KEY_PEM"), spkiPEM(t, make([]byte, ed25519.PublicKeySize)); got != want {
		t.Errorf("PLACEHOLDER_KEY_PEM is\n%s\nwant the all-zero key\n%s", got, want)
	}
}

// The self-test vector is install-hub.sh's, and it holds.
func TestSelftestVector(t *testing.T) {
	script, hub := read(t, scriptFile), read(t, installHub)
	for _, name := range []string{"SELFTEST_KEY_PEM", "SELFTEST_MSG", "SELFTEST_SIG_B64"} {
		if got, want := scriptValue(t, script, name), scriptValue(t, hub, name); got != want {
			t.Errorf("%s differs from deploy/install-hub.sh's", name)
		}
	}
	block, _ := pem.Decode([]byte(scriptValue(t, script, "SELFTEST_KEY_PEM")))
	if block == nil {
		t.Fatal("SELFTEST_KEY_PEM is not PEM")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(scriptValue(t, script, "SELFTEST_SIG_B64"))
	if err != nil {
		t.Fatal(err)
	}
	msg := scriptValue(t, script, "SELFTEST_MSG")
	if !ed25519.Verify(key.(ed25519.PublicKey), []byte(msg), sig) || ed25519.Verify(key.(ed25519.PublicKey), []byte(msg+"."), sig) {
		t.Error("the self-test vector does not hold")
	}
}

// The container gets the layout of deploy/install-hub.sh: the same service
// user, the same settings file and the unit from the release archive.
func TestLayoutMatchesInstallHub(t *testing.T) {
	script, hub := read(t, scriptFile), read(t, installHub)
	between := func(s, start, end string) string {
		t.Helper()
		_, rest, ok := strings.Cut(s, start)
		if !ok {
			t.Fatalf("missing %q", start)
		}
		v, _, ok := strings.Cut(rest, end)
		if !ok {
			t.Fatalf("missing %q after %q", end, start)
		}
		return v
	}
	if got, want := between(script, `cat >/etc/ovp-hub/ovp-hub.env <<'"'EOF'"'`+"\n", "\nEOF\n"),
		between(hub, `cat >"$ENV_DIR/ovp-hub.env" <<'EOF'`+"\n", "\nEOF\n"); got != want {
		t.Errorf("the settings file differs from deploy/install-hub.sh's:\n%s\nwant\n%s", got, want)
	}
	for _, line := range []string{
		"useradd --system --user-group --home-dir /var/lib/ovp-hub --no-create-home --shell /usr/sbin/nologin ovp-hub",
		"chmod 0700 /var/lib/ovp-hub",
		"chmod 0640 /etc/ovp-hub/ovp-hub.env",
		"chown root:ovp-hub /etc/ovp-hub/ovp-hub.env",
		"chown -h ovp-hub:ovp-hub /opt/ovp-hub",
		"ln -sf /opt/ovp-hub/ovp-hub /usr/local/bin/ovp-hub",
		`install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service`,
		"systemctl enable --now ovp-hub.service",
	} {
		// CT_INSTALL's last line ends with the closing quote.
		if !strings.Contains(script, "\n"+line+"\n") && !strings.Contains(script, "\n"+line+"'\n") {
			t.Errorf("%s does not run %q", scriptFile, line)
		}
	}
	for _, v := range []string{"PREFIX=/opt/ovp-hub", "DATA_DIR=/var/lib/ovp-hub", "ENV_DIR=/etc/ovp-hub", "UNIT=/etc/systemd/system/ovp-hub.service"} {
		if !strings.Contains(hub, "\n"+v+"\n") {
			t.Errorf("deploy/install-hub.sh no longer sets %s; update %s to its layout", v, scriptFile)
		}
	}
	unit := read(t, "../../deploy/ovp-hub.service")
	for _, v := range []string{"User=ovp-hub", "Environment=OVP_DATA_DIR=/var/lib/ovp-hub", "EnvironmentFile=-/etc/ovp-hub/ovp-hub.env", "ExecStart=/opt/ovp-hub/ovp-hub serve"} {
		if !strings.Contains(unit, "\n"+v+"\n") {
			t.Errorf("deploy/ovp-hub.service no longer has %s; update %s to its layout", v, scriptFile)
		}
	}
}

// needScript skips a test that runs the script where it cannot run as on a
// Proxmox VE node, unless OVP_TEST_OPENSSL=ed25519 says it must run.
func needScript(t *testing.T) {
	t.Helper()
	skip := t.Skipf
	if os.Getenv("OVP_TEST_OPENSSL") == "ed25519" {
		skip = t.Fatalf
	}
	if runtime.GOOS != "linux" {
		skip("%s runs on a Proxmox VE node (Linux); CI runs this test on Linux", scriptFile)
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		skip("%s supports amd64 and arm64 nodes, not %s", scriptFile, runtime.GOARCH)
	}
	for _, tool := range []string{"bash", "curl", "openssl", "sha256sum", "tar", "od", "awk", "seq"} {
		if _, err := exec.LookPath(tool); err != nil {
			skip("%s not found", tool)
		}
	}
	if out, err := exec.Command("openssl", "version").Output(); err != nil || !strings.HasPrefix(string(out), "OpenSSL 3") {
		skip("needs OpenSSL 3 (found %q)", strings.TrimSpace(string(out)))
	}
}

// testKey is a release key made for one test.
type testKey struct {
	seed string
	pem  string
}

func newTestKey(t *testing.T) testKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{seed: base64.StdEncoding.EncodeToString(priv.Seed()), pem: spkiPEM(t, pub)}
}

func (k testKey) sign(t *testing.T, sums []byte) []byte {
	t.Helper()
	sig, err := ghrelease.Sign(k.seed, sums)
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

// withKey returns a copy of the script with pemKey between the key markers,
// as the release process would leave it, written to dir.
func withKey(t *testing.T, dir, pemKey string) string {
	t.Helper()
	script := read(t, scriptFile)
	old := keyBlock(t, script)
	p := filepath.Join(dir, scriptFile)
	if err := os.WriteFile(p, []byte(strings.Replace(script, old, "RELEASE_KEY_PEM='"+pemKey+"'", 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

const hubUnit = "[Service]\nExecStart=/opt/ovp-hub/ovp-hub serve\n"

// hubArchive returns a release archive of the hub: the binary, the unit and
// a bundled agent. A content of "->target" makes a symbolic link.
func hubArchive(t *testing.T, version string, files map[string]string) []byte {
	t.Helper()
	if files == nil {
		files = map[string]string{
			"ovp-hub":                    "ovp-hub " + version,
			"deploy/ovp-hub.service":     hubUnit,
			"agents/ovp-agent_linux_x64": "agent",
		}
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if target, ok := strings.CutPrefix(files[n], "->"); ok {
			if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: target}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(files[n])), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(files[n]))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	gz.Close()
	return buf.Bytes()
}

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func sumsOf(files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(hexSum(files[n]) + "  " + n + "\n")
	}
	return []byte(b.String())
}

// fakeGitHub plays api.github.com and github.com over TLS. Release files are
// keyed by their path below /tsix2019/omniviewplus/releases/download/.
type fakeGitHub struct {
	api, web *httptest.Server
	caFile   string

	mu      sync.Mutex
	latest  string // tag_name of the latest release; "" answers 503
	files   map[string][]byte
	apiHits int
	webHits int
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{files: map[string][]byte{}}
	g.api = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.apiHits++
		if r.URL.Path != "/repos/tsix2019/omniviewplus/releases/latest" || g.latest == "" {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"url": "x", "tag_name": "` + g.latest + `", "name": "x"}`))
	}))
	g.web = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.webHits++
		b, ok := g.files[strings.TrimPrefix(r.URL.Path, "/tsix2019/omniviewplus/releases/download/")]
		if !ok || !strings.HasPrefix(r.URL.Path, "/tsix2019/omniviewplus/releases/download/") {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(func() { g.api.Close(); g.web.Close() })
	// Both servers use the same test certificate.
	g.caFile = filepath.Join(t.TempDir(), "ca.pem")
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: g.web.Certificate().Raw})
	if err := os.WriteFile(g.caFile, ca, 0o644); err != nil {
		t.Fatal(err)
	}
	return g
}

func (g *fakeGitHub) hits() (api, web int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.apiHits, g.webHits
}

func (g *fakeGitHub) setLatest(tag string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.latest = tag
}

func archName() string { return runtime.GOARCH }

// release publishes a signed release of version and returns its archive.
func (g *fakeGitHub) release(t *testing.T, k testKey, version string) []byte {
	t.Helper()
	arc := hubArchive(t, version, nil)
	listed := map[string][]byte{
		"ovp-hub_" + version + "_linux_" + archName() + ".tar.gz": arc,
		"ovp-hub_" + version + "_windows_amd64.zip":               []byte("windows"),
		"ovp-agent_" + version + "_linux_amd64.tar.gz":            []byte("agent"),
	}
	sums := sumsOf(listed)
	g.mu.Lock()
	defer g.mu.Unlock()
	dir := "v" + version + "/"
	for n, b := range listed {
		g.files[dir+n] = b
	}
	g.files[dir+"SHA256SUMS"] = sums
	g.files[dir+"SHA256SUMS.sig"] = k.sign(t, sums)
	return arc
}

func (g *fakeGitHub) set(path string, b []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[path] = b
}

func (g *fakeGitHub) get(path string) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.files[path]
}

// Fake Proxmox VE tools. Each logs its arguments to $FAKE_DIR/log, one call
// per line (the command of "pct exec ... sh -c" is saved to ct-install.sh).
const (
	fakePct = `#!/bin/sh
case "$1" in
  exec)
    if [ "$4" = sh ] && [ "$5" = -c ]; then
      printf '%s' "$6" >"$FAKE_DIR/ct-install.sh"
      echo "pct exec $2 -- sh -c <script>" >>"$FAKE_DIR/log"
      [ -z "${FAKE_FAIL_INSTALL:-}" ] || exit 1
      exit 0
    fi
    echo "pct $*" >>"$FAKE_DIR/log"
    [ "$4" = hostname ] && [ -z "${FAKE_NO_IP:-}" ] && echo "192.0.2.10 fd00::10"
    exit 0 ;;
  status)
    echo "pct $*" >>"$FAKE_DIR/log"
    exit 2 ;;
  create)
    echo "pct $*" >>"$FAKE_DIR/log"
    [ -z "${FAKE_FAIL_CREATE:-}" ] || exit 1
    while [ $# -gt 0 ]; do
      [ "$1" = --description ] && printf '%s' "$2" >"$FAKE_DIR/description"
      shift
    done ;;
  config)
    echo "pct $*" >>"$FAKE_DIR/log"
    if [ -n "${FAKE_OTHER_CONTAINER:-}" ]; then
      echo "description: somebody else's container"
    else
      echo "arch: amd64"
      echo "description: $(cat "$FAKE_DIR/description")"
    fi ;;
  push)
    echo "pct $*" >>"$FAKE_DIR/log"
    cp "$3" "$FAKE_DIR/pushed" ;;
  *) echo "pct $*" >>"$FAKE_DIR/log" ;;
esac
`
	fakePveam = `#!/bin/sh
echo "pveam $*" >>"$FAKE_DIR/log"
case "$1" in
  available)
    echo "mail            proxmox-mail-gateway-9.0-standard_9.0-1_amd64.tar.zst"
    echo "system          alpine-3.22-default_20250617_amd64.tar.xz"
    echo "system          debian-12-standard_12.12-1_amd64.tar.zst"
    echo "system          debian-13-standard_13.1-1_amd64.tar.zst"
    echo "system          debian-13-standard_13.1-2_amd64.tar.zst"
    echo "system          debian-13-standard_13.1-2_arm64.tar.zst"
    echo "system          debian-13-standard_13.1-2_amd64.tar.zst.bak" ;;
  list)
    echo "NAME                                                        SIZE"
    echo "local:vztmpl/debian-12-standard_12.12-1_amd64.tar.zst      120.37MB" ;;
esac
`
	fakePvesh = `#!/bin/sh
echo "pvesh $*" >>"$FAKE_DIR/log"
echo 123
`
	fakePvesm = `#!/bin/sh
echo "pvesm $*" >>"$FAKE_DIR/log"
`
)

type runResult struct {
	out    string
	err    error
	log    string
	pushed []byte
	ctInst string
}

// run sources script, stubs check_host (root and the Proxmox VE tools; the
// fakes stand in for the tools), points it at g and calls main with args.
// extra holds shell lines run before main.
func run(t *testing.T, g *fakeGitHub, script, extra string, args ...string) runResult {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"pct": fakePct, "pveam": fakePveam, "pvesh": fakePvesh, "pvesm": fakePvesm} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	code := `. "$1" && check_host() { :; } && GITHUB_API="$2" && GITHUB_WEB="$3" && ` + extra + `
shift 3
main "$@"`
	cmd := exec.Command("bash", append([]string{"-c", code, "bash", script, g.api.URL, g.web.URL}, args...)...)
	cmd.Env = append(os.Environ(),
		"OVP_PROXMOX_LIB=1",
		"CURL_CA_BUNDLE="+g.caFile,
		"FAKE_DIR="+dir,
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	out, err := cmd.CombinedOutput()
	r := runResult{out: string(out), err: err}
	if b, err := os.ReadFile(filepath.Join(dir, "log")); err == nil {
		r.log = string(b)
	}
	r.pushed, _ = os.ReadFile(filepath.Join(dir, "pushed"))
	if b, err := os.ReadFile(filepath.Join(dir, "ct-install.sh")); err == nil {
		r.ctInst = string(b)
	}
	return r
}

// refused checks that a run failed with want in its output and that no
// container was created or started.
func refused(t *testing.T, r runResult, want string) {
	t.Helper()
	if r.err == nil {
		t.Fatalf("the script succeeded; want a refusal containing %q\n%s", want, r.out)
	}
	if !strings.Contains(r.out, want) {
		t.Errorf("output lacks %q:\n%s", want, r.out)
	}
	for _, c := range []string{"pct create", "pct push", "pct start"} {
		if strings.Contains(r.log, c) {
			t.Errorf("ran %s although the release was refused:\n%s", c, r.log)
		}
	}
}

func TestInstallsAVerifiedRelease(t *testing.T) {
	needScript(t)
	g := newFakeGitHub(t)
	k := newTestKey(t)
	arc := g.release(t, k, "0.5.0")
	g.setLatest("v0.5.0")
	script := withKey(t, t.TempDir(), k.pem)

	r := run(t, g, script, ":")
	if r.err != nil {
		t.Fatalf("the script failed: %v\n%s", r.err, r.out)
	}
	for _, want := range []string{msgVerified, "downloaded and verified ovp-hub_0.5.0_linux_" + archName() + ".tar.gz",
		"OmniViewPlus hub 0.5.0 is running in container 123.", "Open http://192.0.2.10:4399",
		"pct exec 123 -- cat /var/lib/ovp-hub/setup-code"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	tmpl := "debian-13-standard_13.1-2_" + archName() + ".tar.zst"
	wantLog := []string{
		"pveam update",
		"pveam available --section system",
		"pveam list local",
		"pveam download local " + tmpl,
		"pvesh get /cluster/nextid",
		"pvesm status --storage local-lvm",
		"pct create 123 local:vztmpl/" + tmpl + " --hostname omniviewplus --ostype debian --unprivileged 1 --features nesting=1 --cores 1 --memory 512 --swap 512 --rootfs local-lvm:4 --net0 name=eth0,bridge=vmbr0,ip=dhcp --onboot 1 --tags omniviewplus --description OmniViewPlus hub (https://github.com/tsix2019/omniviewplus) ovp-run-",
		"pct start 123",
		"pct exec 123 -- hostname -I",
		"pct exec 123 -- env DEBIAN_FRONTEND=noninteractive apt-get -qq update",
		"pct exec 123 -- env DEBIAN_FRONTEND=noninteractive apt-get -qq -y full-upgrade",
		"pct push 123 ",
		"pct exec 123 -- sh -c <script>",
		"pct exec 123 -- systemctl is-active --quiet ovp-hub.service",
	}
	lines := strings.Split(strings.TrimSpace(r.log), "\n")
	if len(lines) != len(wantLog) {
		t.Fatalf("calls:\n%s\nwant %d calls:\n%s", r.log, len(wantLog), strings.Join(wantLog, "\n"))
	}
	for i, want := range wantLog {
		if !strings.HasPrefix(lines[i], want) || (!strings.HasSuffix(want, " ") && !strings.HasSuffix(want, "ovp-run-") && lines[i] != want) {
			t.Errorf("call %d is\n  %s\nwant\n  %s", i+1, lines[i], want)
		}
	}
	if !regexp.MustCompile(` ovp-run-[0-9a-f]{16}$`).MatchString(lines[6]) {
		t.Errorf("pct create does not end with a run marker: %q", lines[6])
	}
	if !strings.HasSuffix(lines[11], " /root/ovp-hub.tar.gz --perms 0600") {
		t.Errorf("the archive is pushed as %q", lines[11])
	}
	if !bytes.Equal(r.pushed, arc) {
		t.Error("the file pushed into the container is not the verified archive")
	}
	if r.ctInst != scriptVar(t, script, "CT_INSTALL") {
		t.Error("the command run in the container is not CT_INSTALL")
	}
	if api, _ := g.hits(); api != 1 {
		t.Errorf("api.github.com was asked %d times, want 1", api)
	}
}

// scriptVar returns the value of a variable of the sourced script.
func scriptVar(t *testing.T, script, name string) string {
	t.Helper()
	cmd := exec.Command("bash", "-c", `. "$1" && printf %s "${!2}"`, "bash", script, name)
	cmd.Env = append(os.Environ(), "OVP_PROXMOX_LIB=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// CT_INSTALL runs under the container's /bin/sh (dash on Debian).
func TestContainerInstallSyntax(t *testing.T) {
	needScript(t)
	script := scriptVar(t, scriptFile, "CT_INSTALL")
	for _, sh := range []string{"sh", "dash"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		if out, err := exec.Command(sh, "-n", "-c", script).CombinedOutput(); err != nil {
			t.Errorf("%s -n: %v\n%s", sh, err, out)
		}
	}
}

func TestOptions(t *testing.T) {
	needScript(t)
	g := newFakeGitHub(t)
	k := newTestKey(t)
	g.release(t, k, "0.5.1")
	script := withKey(t, t.TempDir(), k.pem)

	r := run(t, g, script, ":", "--version", "v0.5.1", "--ctid", "200", "--hostname", "mon",
		"--storage", "fast", "--template-storage", "tmpl", "--bridge", "vmbr1", "--ip", "192.168.1.50/24",
		"--gateway", "192.168.1.1", "--cores", "2", "--memory", "1024", "--disk", "8", "--no-os-upgrade")
	if r.err != nil {
		t.Fatalf("the script failed: %v\n%s", r.err, r.out)
	}
	if api, _ := g.hits(); api != 0 {
		t.Errorf("api.github.com was asked although --version was given")
	}
	for _, want := range []string{
		"pct status 200",
		"pvesm status --storage fast",
		"pveam list tmpl",
		"pct create 200 tmpl:vztmpl/debian-13-standard_13.1-2_" + archName() + ".tar.zst --hostname mon --ostype debian --unprivileged 1 --features nesting=1 --cores 2 --memory 1024 --swap 512 --rootfs fast:8 --net0 name=eth0,bridge=vmbr1,ip=192.168.1.50/24,gw=192.168.1.1 --onboot 1",
	} {
		if !strings.Contains(r.log, want) {
			t.Errorf("calls lack %q:\n%s", want, r.log)
		}
	}
	if strings.Contains(r.log, "pvesh") || strings.Contains(r.log, "apt-get") {
		t.Errorf("asked pvesh for an ID or ran apt-get:\n%s", r.log)
	}
}

// Values that would add options to pct's comma-separated lists, or that are
// not what the option takes, stop the script before anything is downloaded.
func TestRefusesBadValues(t *testing.T) {
	needScript(t)
	g := newFakeGitHub(t)
	k := newTestKey(t)
	g.release(t, k, "0.5.0")
	g.setLatest("v0.5.0")
	script := withKey(t, t.TempDir(), k.pem)
	for _, args := range [][]string{
		{"--bridge", "vmbr0,firewall=0"},
		{"--bridge", "vmbr0\nx"},
		{"--ip", "dhcp,ip6=auto"},
		{"--ip", "10.0.0.5/24\ndhcp"},
		{"--storage", "local-lvm:100"},
		{"--hostname", "Bad_Name"},
		{"--ctid", "12"},
		{"--memory", "512M"},
		{"--gateway", "10.0.0.1"},
		{"--version", "latest"},
		{"--version"},
		{"--unknown"},
	} {
		r := run(t, g, script, ":", args...)
		refused(t, r, "ovp-proxmox: error: ")
		if api, web := g.hits(); api+web != 0 {
			t.Fatalf("%q: downloaded before checking the options", args)
		}
	}
}

// Decision P3-m, fail safe: the all-zero placeholder key is refused before
// any download, also when the PEM is written differently.
func TestRefusesThePlaceholderKey(t *testing.T) {
	needScript(t)
	g := newFakeGitHub(t)
	g.setLatest("v0.5.0")
	zero := spkiPEM(t, make([]byte, ed25519.PublicKeySize))
	for name, script := range map[string]string{
		"as committed":    scriptFile,
		"trailing space":  withKey(t, t.TempDir(), zero+"\n"),
		"leading newline": withKey(t, t.TempDir(), "\n"+zero),
	} {
		t.Run(name, func(t *testing.T) {
			if name == "as committed" && !strings.Contains(read(t, scriptFile), "\nRELEASE_KEY_PEM='"+zero+"'\n") {
				t.Skip("the committed script holds a real release key")
			}
			r := run(t, g, script, ":")
			refused(t, r, msgKeyNotSet)
			if api, web := g.hits(); api+web != 0 {
				t.Errorf("made %d API and %d download requests with the placeholder key", api, web)
			}
		})
	}
}

func TestRefusesBadSignatures(t *testing.T) {
	needScript(t)
	k := newTestKey(t)
	other := newTestKey(t)
	for _, c := range []struct {
		name   string
		change func(g *fakeGitHub)
		want   string
	}{
		{"other key", func(g *fakeGitHub) {
			g.set("v0.5.0/SHA256SUMS.sig", other.sign(t, g.get("v0.5.0/SHA256SUMS")))
		}, msgMismatch},
		{"changed SHA256SUMS", func(g *fakeGitHub) {
			g.set("v0.5.0/SHA256SUMS", append(g.get("v0.5.0/SHA256SUMS"), []byte(hexSum([]byte("x"))+"  extra\n")...))
		}, msgMismatch},
		{"no signature", func(g *fakeGitHub) {
			g.mu.Lock()
			delete(g.files, "v0.5.0/SHA256SUMS.sig")
			g.mu.Unlock()
		}, "could not download SHA256SUMS.sig"},
		{"not base64", func(g *fakeGitHub) {
			g.set("v0.5.0/SHA256SUMS.sig", bytes.Repeat([]byte("!"), 88))
		}, msgBadSigFile},
		{"two lines", func(g *fakeGitHub) {
			g.set("v0.5.0/SHA256SUMS.sig", append(append([]byte{}, g.get("v0.5.0/SHA256SUMS.sig")...), "\n\n"...))
		}, msgBadSigFile},
		{"archive changed", func(g *fakeGitHub) {
			g.set("v0.5.0/ovp-hub_0.5.0_linux_"+archName()+".tar.gz", hubArchive(t, "0.5.0-evil", nil))
		}, "SHA-256 mismatch for ovp-hub_0.5.0_linux_" + archName() + ".tar.gz"},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newFakeGitHub(t)
			g.release(t, k, "0.5.0")
			g.setLatest("v0.5.0")
			c.change(g)
			r := run(t, g, withKey(t, t.TempDir(), k.pem), ":")
			refused(t, r, c.want)
			if verified := strings.Contains(r.out, msgVerified); verified != (c.name == "archive changed") {
				t.Errorf("output says %q: %v, want %v:\n%s", msgVerified, verified, !verified, r.out)
			}
		})
	}
}

// D43: a signed SHA256SUMS of another release does not pass for the asked
// one, and the archive must hold the hub and its unit.
func TestRefusesOtherReleases(t *testing.T) {
	needScript(t)
	k := newTestKey(t)

	t.Run("replayed SHA256SUMS", func(t *testing.T) {
		g := newFakeGitHub(t)
		g.release(t, k, "0.4.0")
		g.setLatest("v0.5.0")
		for _, n := range []string{"SHA256SUMS", "SHA256SUMS.sig", "ovp-hub_0.4.0_linux_" + archName() + ".tar.gz"} {
			g.set("v0.5.0/"+n, g.get("v0.4.0/"+n))
		}
		refused(t, run(t, g, withKey(t, t.TempDir(), k.pem), ":"), "the release v0.5.0 lists no ovp-hub_0.5.0_linux_"+archName()+".tar.gz")
	})
	t.Run("invalid tag", func(t *testing.T) {
		g := newFakeGitHub(t)
		g.setLatest("v0.5.0;rm")
		refused(t, run(t, g, withKey(t, t.TempDir(), k.pem), ":"), "api.github.com named an invalid release tag")
	})
	t.Run("API unreachable", func(t *testing.T) {
		g := newFakeGitHub(t)
		refused(t, run(t, g, withKey(t, t.TempDir(), k.pem), ":"), "pin one with --version X.Y.Z")
	})
	// A signed archive that is not laid out as a hub release.
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"without the unit":   {map[string]string{"ovp-hub": "x"}, "does not contain deploy/ovp-hub.service"},
		"without the binary": {map[string]string{"deploy/ovp-hub.service": hubUnit}, "does not contain ovp-hub"},
		"unit is a symlink":  {map[string]string{"ovp-hub": "x", "deploy/ovp-hub.service": "->/etc/shadow"}, "deploy/ovp-hub.service in"},
		"binary is a symlink": {map[string]string{"ovp-hub": "->/bin/sh", "deploy/ovp-hub.service": hubUnit},
			"ovp-hub in ovp-hub_0.5.0_linux_" + archName() + ".tar.gz is not a regular file"},
		"another unit": {map[string]string{"ovp-hub": "x", "deploy/ovp-hub.service": "[Service]\nExecStart=/bin/sh\n"},
			"is not the hub's unit"},
	} {
		t.Run("archive "+name, func(t *testing.T) {
			g := newFakeGitHub(t)
			arc := hubArchive(t, "0.5.0", c.files)
			listed := map[string][]byte{"ovp-hub_0.5.0_linux_" + archName() + ".tar.gz": arc}
			sums := sumsOf(listed)
			g.set("v0.5.0/SHA256SUMS", sums)
			g.set("v0.5.0/SHA256SUMS.sig", k.sign(t, sums))
			g.set("v0.5.0/ovp-hub_0.5.0_linux_"+archName()+".tar.gz", arc)
			refused(t, run(t, g, withKey(t, t.TempDir(), k.pem), ":", "--version", "0.5.0"), c.want)
		})
	}
}

// An openssl that cannot verify Ed25519 (OpenSSL 1.1.1, LibreSSL) stops the
// install: there is no fallback to the SHA-256 alone.
func TestRefusesWithoutEd25519(t *testing.T) {
	needScript(t)
	g := newFakeGitHub(t)
	k := newTestKey(t)
	g.release(t, k, "0.5.0")
	g.setLatest("v0.5.0")
	// openssl without pkeyutl -rawin: every pkeyutl call fails.
	extra := `openssl() { if [ "$1" = pkeyutl ]; then return 1; fi; command openssl "$@"; }`
	r := run(t, g, withKey(t, t.TempDir(), k.pem), extra)
	refused(t, r, msgNoEd25519)
	if api, web := g.hits(); api+web != 0 {
		t.Errorf("downloaded although openssl cannot verify the signature")
	}
}

// A container this run created but could not finish is stopped and
// destroyed, unless --keep-on-failure is given.
func TestRemovesAnUnfinishedContainer(t *testing.T) {
	needScript(t)
	g := newFakeGitHub(t)
	k := newTestKey(t)
	g.release(t, k, "0.5.0")
	g.setLatest("v0.5.0")
	script := withKey(t, t.TempDir(), k.pem)
	for _, c := range []struct {
		name, extra, want string
		keep              bool
	}{
		{"install fails", "export FAKE_FAIL_INSTALL=1", "installing the hub in container 123 failed", false},
		{"no address", "export FAKE_NO_IP=1; sleep() { :; }", "container 123 got no IPv4 address", false},
		{"kept", "export FAKE_FAIL_INSTALL=1", "keeping the unfinished container 123 (--keep-on-failure)", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			args := []string{"--no-os-upgrade"}
			if c.keep {
				args = append(args, "--keep-on-failure")
			}
			r := run(t, g, script, c.extra, args...)
			if r.err == nil || !strings.Contains(r.out, c.want) {
				t.Fatalf("want a failure with %q: %v\n%s", c.want, r.err, r.out)
			}
			destroyed := strings.Contains(r.log, "pct config 123\npct stop 123\npct destroy 123\n")
			if destroyed == c.keep {
				t.Errorf("destroyed=%v with --keep-on-failure=%v:\n%s", destroyed, c.keep, r.log)
			}
		})
	}
	// pct create fails (the ID was taken meanwhile): nothing is ours to destroy.
	r := run(t, g, script, "export FAKE_FAIL_CREATE=1")
	if r.err == nil || !strings.Contains(r.out, "pct create failed") {
		t.Fatalf("want pct create failed: %v\n%s", r.err, r.out)
	}
	if strings.Contains(r.log, "pct destroy") || strings.Contains(r.log, "pct stop") || strings.Contains(r.log, "pct config") {
		t.Errorf("touched container 123 after a failed pct create:\n%s", r.log)
	}
	// The container under our ID no longer carries this run's marker:
	// somebody else's, so it is left alone.
	r = run(t, g, script, "export FAKE_FAIL_INSTALL=1 FAKE_OTHER_CONTAINER=1", "--no-os-upgrade")
	if r.err == nil || !strings.Contains(r.out, "does not carry this run's marker") {
		t.Fatalf("want the marker warning: %v\n%s", r.err, r.out)
	}
	if strings.Contains(r.log, "pct destroy") || strings.Contains(r.log, "pct stop") || !strings.Contains(r.log, "pct config 123") {
		t.Errorf("want pct config and no stop or destroy:\n%s", r.log)
	}
	// A refusal before pct create destroys nothing (no container is ours).
	r = run(t, g, script, ":", "--bridge", "bad,x")
	if strings.Contains(r.log, "pct destroy") {
		t.Errorf("destroyed a container it did not create:\n%s", r.log)
	}
}
