package deploy

// Tests of install-hub.sh's SHA256SUMS.sig check (D42) and of how it picks
// the release (D43). The script runs under every POSIX shell found (sh,
// dash, bash, busybox sh) against local fake GitHub servers; nothing here
// uses the network.
//
// OVP_TEST_OPENSSL names what the openssl on PATH must be able to do, so a
// run that is meant to cover it cannot silently skip:
//
//	ed25519  verifies Ed25519 (OpenSSL 3.0 or newer)
//	old      present but cannot (OpenSSL 1.1.1)
//	none     not installed

import (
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
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

const (
	keyBegin = "# BEGIN OVP RELEASE KEY"
	keyEnd   = "# END OVP RELEASE KEY"

	msgKeyNotSet   = "release key not set"
	msgSkip        = "no release key is embedded in this script; skipping the SHA256SUMS signature check"
	msgNoEd25519   = "--github-mirror needs a signature check, but this openssl cannot verify Ed25519 signatures (OpenSSL 3.0 or newer is needed"
	msgNoOpenSSL   = "--github-mirror needs a signature check, but openssl is not installed"
	msgWaysOut     = "run without --github-mirror, install or upgrade to OpenSSL 3.0 or newer, or verify by hand and install the archive manually (see the docs)"
	msgWarnOld     = "warning: this openssl cannot verify Ed25519 signatures; SHA256SUMS is checked by its SHA-256 only"
	msgWarnMissing = "warning: openssl is not installed; SHA256SUMS is checked by its SHA-256 only"
	msgMismatch    = "SHA256SUMS.sig does not match SHA256SUMS: refusing to install"
	msgBadSigFile  = "SHA256SUMS.sig is not a base64 Ed25519 signature: refusing to install"
	msgVerified    = "verified SHA256SUMS.sig with the release key"
	msgPinVersion  = "pin the release with --version"
)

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
// of a line of the script.
func scriptValue(t *testing.T, script, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(script, "\n"+name+"='")
	if !ok {
		t.Fatalf("install-hub.sh does not assign %s", name)
	}
	v, _, ok := strings.Cut(rest, "'")
	if !ok {
		t.Fatalf("install-hub.sh: unterminated value of %s", name)
	}
	return v
}

// The key between the markers is exactly internal/ghrelease/pubkey.go's.
// After "relsign keygen -write", "relsign pem" prints what goes there.
func TestInstallHubKeyMatchesPubkeyGo(t *testing.T) {
	script := read(t, "install-hub.sh")
	_, rest, ok := strings.Cut(script, "\n"+keyBegin+"\n")
	if !ok {
		t.Fatalf("install-hub.sh lacks the line %q", keyBegin)
	}
	block, _, ok := strings.Cut(rest, "\n"+keyEnd+"\n")
	if !ok {
		t.Fatalf("install-hub.sh lacks the line %q after %q", keyEnd, keyBegin)
	}
	raw, err := base64.StdEncoding.DecodeString(ghrelease.PublicKeyBase64)
	if err != nil {
		t.Fatal(err)
	}
	if want := "RELEASE_KEY_PEM='" + spkiPEM(t, raw) + "'"; block != want {
		t.Errorf("the key block of install-hub.sh is\n%s\nwant (from internal/ghrelease/pubkey.go; see relsign pem)\n%s", block, want)
	}
	if got, want := scriptValue(t, script, "PLACEHOLDER_KEY_PEM"), spkiPEM(t, make([]byte, ed25519.PublicKeySize)); got != want {
		t.Errorf("PLACEHOLDER_KEY_PEM is\n%s\nwant the all-zero key\n%s", got, want)
	}
}

// The self-test vector holds a good signature, and fails for any other
// message.
func TestInstallHubSelftestVector(t *testing.T) {
	script := read(t, "install-hub.sh")
	block, _ := pem.Decode([]byte(scriptValue(t, script, "SELFTEST_KEY_PEM")))
	if block == nil {
		t.Fatal("SELFTEST_KEY_PEM is not PEM")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pub, ok := key.(ed25519.PublicKey)
	if !ok {
		t.Fatalf("SELFTEST_KEY_PEM is a %T", key)
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(scriptValue(t, script, "SELFTEST_SIG_B64"))
	if err != nil {
		t.Fatal(err)
	}
	msg := scriptValue(t, script, "SELFTEST_MSG")
	if !ed25519.Verify(pub, []byte(msg), sig) {
		t.Error("the self-test signature does not verify")
	}
	// The script's tampered message is the same one with a "." appended.
	if ed25519.Verify(pub, []byte(msg+"."), sig) {
		t.Error("the self-test signature verifies a tampered message")
	}
	if strings.ContainsAny(msg, "%\\\n") {
		t.Error("SELFTEST_MSG must be printable by printf without escapes or newlines")
	}
}

// shellCmd is a shell to run the script under.
type shellCmd struct {
	name string
	argv []string
}

// shells returns every distinct POSIX shell found: sh, dash, bash and
// busybox sh (one binary may go by several names). It skips the test where
// the script cannot run, unless OVP_TEST_OPENSSL says it must.
func shells(t *testing.T) []shellCmd {
	t.Helper()
	skip := t.Skip
	if os.Getenv("OVP_TEST_OPENSSL") != "" {
		skip = t.Fatal
	}
	if runtime.GOOS != "linux" {
		// The script refuses anything but Linux (uname -s).
		skip("install-hub.sh runs on Linux; run these tests there or in Docker")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		if _, err := exec.LookPath("wget"); err != nil {
			skip("neither curl nor wget found")
		}
	}
	var seen []os.FileInfo
	var out []shellCmd
next:
	for _, name := range []string{"sh", "dash", "bash", "busybox"} {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		for _, s := range seen {
			if os.SameFile(s, fi) {
				continue next
			}
		}
		seen = append(seen, fi)
		argv := []string{p}
		if name == "busybox" {
			argv = append(argv, "sh")
		}
		label := name
		if real, err := filepath.EvalSymlinks(p); err == nil && filepath.Base(real) != name {
			label += "=" + filepath.Base(real)
		}
		out = append(out, shellCmd{name: label, argv: argv})
	}
	if len(out) == 0 {
		skip("no POSIX shell found")
	}
	return out
}

// fakeGitHub plays api.github.com, github.com and a mirror in front of it.
// Release files are keyed by their path below /<repo>/releases/, e.g.
// "download/v1.2.0/SHA256SUMS". The mirror serves mirrorFiles when set (a
// dishonest mirror), else the same files as github.com.
type fakeGitHub struct {
	api, web, mirror *httptest.Server
	apiBody          string // "" answers 503
	files            map[string][]byte
	mirrorFiles      map[string][]byte

	mu        sync.Mutex
	apiHits   int
	webPaths  []string
	mirrorReq []string
}

const repoPath = "/tsix2019/omniviewplus/releases/"

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{files: map[string][]byte{}}
	g.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.apiHits++
		body := g.apiBody
		g.mu.Unlock()
		if r.URL.Path != "/repos/tsix2019/omniviewplus/releases/latest" || body == "" {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	g.web = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.webPaths = append(g.webPaths, r.URL.Path)
		b, ok := lookup(r.URL.Path, g.files)
		g.mu.Unlock()
		serve(w, b, ok)
	}))
	g.mirror = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// "<mirror>/<github URL>": the original URL follows the first "/".
		orig := strings.TrimPrefix(r.URL.Path, "/")
		g.mu.Lock()
		g.mirrorReq = append(g.mirrorReq, r.URL.Path)
		files := g.files
		if g.mirrorFiles != nil {
			files = g.mirrorFiles
		}
		b, ok := lookup(strings.TrimPrefix(orig, g.web.URL), files)
		g.mu.Unlock()
		serve(w, b, ok && strings.HasPrefix(orig, g.web.URL+"/"))
	}))
	t.Cleanup(func() { g.api.Close(); g.web.Close(); g.mirror.Close() })
	return g
}

// lookup returns the file at the release path, under g.mu.
func lookup(path string, files map[string][]byte) ([]byte, bool) {
	b, ok := files[strings.TrimPrefix(path, repoPath)]
	return b, ok && strings.HasPrefix(path, repoPath)
}

func serve(w http.ResponseWriter, b []byte, ok bool) {
	if !ok {
		http.NotFound(w, nil)
		return
	}
	w.Write(b)
}

// sync orders the test's changes to g before the script's requests, and the
// handlers' records of them before the test reads them: the race detector
// cannot see that order through the script process.
func (g *fakeGitHub) sync() {
	g.mu.Lock()
	g.mu.Unlock()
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

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// sumsOf returns a SHA256SUMS file listing files, sorted by name.
func sumsOf(files map[string][]byte) []byte {
	var names []string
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

func archive(version string) []byte { return []byte("ovp-hub " + version + " archive") }

func archiveName(version string) string { return "ovp-hub_" + version + "_linux_amd64.tar.gz" }

// addRelease publishes a signed release of version under dir ("download/v<version>"
// or "latest/download") in files. extra lists more archive versions in the
// same SHA256SUMS. It returns the SHA256SUMS.
func addRelease(t *testing.T, files map[string][]byte, dir string, k testKey, version string, extra ...string) []byte {
	t.Helper()
	listed := map[string][]byte{
		archiveName(version):                           archive(version),
		"ovp-agent_" + version + "_linux_amd64":        []byte("agent"),
		"ovp-hub_" + version + "_windows_amd64.zip":    []byte("windows"),
		"ovp-agent_" + version + "_linux_amd64.tar.gz": []byte("agent archive"),
	}
	for _, v := range extra {
		listed[archiveName(v)] = archive(v)
	}
	sums := sumsOf(listed)
	files[dir+"/SHA256SUMS"] = sums
	files[dir+"/SHA256SUMS.sig"] = k.sign(t, sums)
	for n, b := range listed {
		files[dir+"/"+n] = b
	}
	return sums
}

// runOpts says how download_release runs.
type runOpts struct {
	mirror  bool
	version string
	key     string // RELEASE_KEY_PEM; "" keeps the script's own
	path    string // PATH; "" keeps the test's
}

// runDownload sources install-hub.sh with OVP_INSTALL_HUB_LIB=1 under sh,
// points it at g and runs download_release. On success the output ends
// with "installed <file>: <contents>".
func runDownload(t *testing.T, sh shellCmd, g *fakeGitHub, o runOpts) (int, string) {
	t.Helper()
	script, err := filepath.Abs("install-hub.sh")
	if err != nil {
		t.Fatal(err)
	}
	body := `. "$1" || exit 99
GITHUB_API=$T_API
GITHUB_WEB=$T_WEB
MIRROR=$T_MIRROR
VERSION=$T_VERSION
[ -z "$T_KEY" ] || RELEASE_KEY_PEM=$T_KEY
ARCH=amd64
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
download_release
printf 'installed %s: ' "$file"
cat "$TMP/$file"
`
	args := append(append([]string{}, sh.argv[1:]...), "-c", body, "install-hub-test", script)
	cmd := exec.Command(sh.argv[0], args...)
	mirror := ""
	if o.mirror {
		mirror = g.mirror.URL
	}
	cmd.Env = append(os.Environ(), "OVP_INSTALL_HUB_LIB=1", "T_API="+g.api.URL, "T_WEB="+g.web.URL,
		"T_MIRROR="+mirror, "T_VERSION="+o.version, "T_KEY="+o.key)
	if o.path != "" {
		cmd.Env = append(cmd.Env, "PATH="+o.path)
	}
	g.sync()
	out, err := cmd.CombinedOutput()
	g.sync()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), string(out)
	} else if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

// pathWith returns a PATH whose first directory holds an openssl script
// with body.
func pathWith(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openssl"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

// fakeOpenSSLAcceptsAll decodes "openssl base64 -d [-A] [-in F] [-out F]"
// with base64(1) and answers every other command with success.
const fakeOpenSSLAcceptsAll = `if [ "$1" = base64 ]; then
  in=/dev/stdin out=/dev/stdout
  while [ $# -gt 0 ]; do
    case "$1" in
      -in) in=$2; shift ;;
      -out) out=$2; shift ;;
    esac
    shift
  done
  base64 -d <"$in" >"$out"
  exit
fi
echo Signature Verified Successfully`

// pathWithoutOpenSSL returns a PATH of one directory linking to every
// command on PATH except openssl.
func pathWithoutOpenSSL(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Name() == "openssl" {
				continue
			}
			link := filepath.Join(dir, e.Name())
			if _, err := os.Lstat(link); err == nil {
				continue
			}
			os.Symlink(filepath.Join(d, e.Name()), link)
		}
	}
	return dir
}

func wantOut(t *testing.T, name string, code int, out string, wantCode int, parts ...string) {
	t.Helper()
	if (wantCode == 0) != (code == 0) {
		t.Errorf("%s: exit %d, want %d\n%s", name, code, wantCode, out)
		return
	}
	for _, p := range parts {
		if !strings.Contains(out, p) {
			t.Errorf("%s: output lacks %q\n%s", name, p, out)
		}
	}
}

// standard sets up v1.2.0 as the latest release, signed with k, published
// both by tag and under releases/latest, the API naming it.
func standard(t *testing.T, k testKey) *fakeGitHub {
	t.Helper()
	g := newFakeGitHub(t)
	g.apiBody = `{"url":"x","body":"see \"tag_name\": \"v0.0.1\"","tag_name":"v1.2.0","name":"v1.2.0"}`
	addRelease(t, g.files, "download/v1.2.0", k, "1.2.0")
	addRelease(t, g.files, "latest/download", k, "1.2.0")
	addRelease(t, g.files, "download/v1.1.0", k, "1.1.0")
	return g
}

// Paths that run before openssl is asked anything, or with a fake one: the
// release key, the openssl checks, the release tag and the .sig format.
func TestInstallHubSignaturePolicy(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.name, func(t *testing.T) {
			k := newTestKey(t)
			installed := "installed " + archiveName("1.2.0") + ": " + string(archive("1.2.0"))

			// The script's own key is still the placeholder: with a mirror
			// nothing can be verified, so it refuses; without one it keeps
			// the TLS-plus-SHA-256 install and says the check is skipped.
			if ghrelease.HasKey() {
				t.Log("a real release key is embedded; the placeholder cases use PLACEHOLDER_KEY_PEM")
			}
			placeholder := scriptValue(t, read(t, "install-hub.sh"), "PLACEHOLDER_KEY_PEM")
			g := standard(t, k)
			code, out := runDownload(t, sh, g, runOpts{mirror: true, key: placeholder})
			wantOut(t, "placeholder, mirror", code, out, 1, msgKeyNotSet)
			code, out = runDownload(t, sh, g, runOpts{key: placeholder})
			wantOut(t, "placeholder, no mirror", code, out, 0, msgSkip, installed)

			// An openssl that fails everything, and one that decodes base64
			// but accepts every signature (the tampered self-test message
			// catches it).
			for _, c := range []struct{ name, openssl string }{
				{"openssl fails", "exit 1"},
				{"openssl accepts anything", fakeOpenSSLAcceptsAll},
			} {
				code, out = runDownload(t, sh, g, runOpts{mirror: true, key: k.pem, path: pathWith(t, c.openssl)})
				wantOut(t, c.name+", mirror", code, out, 1, msgNoEd25519, msgWaysOut)
				if strings.Contains(out, "installed ") {
					t.Errorf("%s, mirror: the archive was used\n%s", c.name, out)
				}
				code, out = runDownload(t, sh, g, runOpts{key: k.pem, path: pathWith(t, c.openssl)})
				wantOut(t, c.name+", no mirror", code, out, 0, msgWarnOld, installed)
			}

			noOpenSSL := pathWithoutOpenSSL(t)
			code, out = runDownload(t, sh, g, runOpts{mirror: true, key: k.pem, path: noOpenSSL})
			wantOut(t, "no openssl, mirror", code, out, 1, msgNoOpenSSL, msgWaysOut)
			code, out = runDownload(t, sh, g, runOpts{key: k.pem, path: noOpenSSL})
			wantOut(t, "no openssl, no mirror", code, out, 0, msgWarnMissing, installed)

			// D43: with a mirror the tag must come from the API.
			down := standard(t, k)
			down.apiBody = ""
			code, out = runDownload(t, sh, down, runOpts{mirror: true, key: k.pem, path: noOpenSSL})
			wantOut(t, "API down, mirror", code, out, 1, msgPinVersion)
			if len(down.mirrorReq) != 0 {
				t.Errorf("API down, mirror: the mirror was asked for %q", down.mirrorReq)
			}
			for _, bad := range []string{"1.2", "v1.2.0", "1.2.0/../x", "1.2.0\nx", "../../x"} {
				code, out = runDownload(t, sh, g, runOpts{mirror: true, version: bad, key: k.pem})
				wantOut(t, "--version "+bad, code, out, 1, "invalid --version")
			}
			for _, tag := range []string{"1.2.0", "v1.2", "v1.2.0/../../x", "latest", ""} {
				evil := standard(t, k)
				evil.apiBody = `{"tag_name":"` + tag + `"}`
				code, out = runDownload(t, sh, evil, runOpts{mirror: true, key: k.pem})
				wantOut(t, "API tag "+tag, code, out, 1, "invalid release tag")
			}

			// The .sig must be exactly 88 base64 characters and at most one
			// final newline; it is checked before openssl is asked.
			good := strings.TrimSuffix(string(g.files["download/v1.2.0/SHA256SUMS.sig"]), "\n")
			for name, sig := range map[string]string{
				"CRLF":              good + "\r\n",
				"two newlines":      good + "\n\n",
				"leading newline":   "\n" + good,
				"newline inside":    good[:40] + "\n" + good[40:],
				"short":             good[1:],
				"non-canonical":     good[:85] + "B==", // canonical is one of A, Q, g, w
				"no padding":        good[:86] + "AA",
				"empty":             "",
				"trailing space":    good + " ",
				"two signatures":    good + "\n" + good + "\n",
				"url-safe alphabet": strings.NewReplacer("+", "-", "/", "_").Replace(good),
			} {
				if sig == good {
					continue // no "+" or "/" to replace in this signature
				}
				bad := standard(t, k)
				bad.files["download/v1.2.0/SHA256SUMS.sig"] = []byte(sig)
				code, out = runDownload(t, sh, bad, runOpts{key: k.pem, path: noOpenSSL})
				wantOut(t, "sig "+name, code, out, 1, msgBadSigFile)
			}
			missing := standard(t, k)
			delete(missing.files, "download/v1.2.0/SHA256SUMS.sig")
			code, out = runDownload(t, sh, missing, runOpts{key: k.pem, path: noOpenSSL})
			wantOut(t, "sig missing", code, out, 1, "could not download SHA256SUMS.sig")
		})
	}
}

// ed25519OK reports whether the script's self-test passes with the openssl
// on PATH; OVP_TEST_OPENSSL turns a mismatch into a failure.
func ed25519OK(t *testing.T, sh shellCmd) bool {
	t.Helper()
	script, _ := filepath.Abs("install-hub.sh")
	cmd := exec.Command(sh.argv[0], append(append([]string{}, sh.argv[1:]...), "-c",
		`. "$1"; TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT; if ed25519_ok; then echo yes; else echo no; fi`, "t", script)...)
	cmd.Env = append(os.Environ(), "OVP_INSTALL_HUB_LIB=1")
	out, err := cmd.Output() // stdout only: the hook notes itself on stderr
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ok := strings.TrimSpace(string(out)) == "yes"
	_, lookErr := exec.LookPath("openssl")
	switch want := os.Getenv("OVP_TEST_OPENSSL"); want {
	case "ed25519":
		if !ok {
			t.Fatalf("OVP_TEST_OPENSSL=ed25519, but the self-test fails: %s", out)
		}
	case "old":
		if ok || lookErr != nil {
			t.Fatalf("OVP_TEST_OPENSSL=old, but openssl is missing (%v) or passes the self-test (%v)", lookErr, ok)
		}
	case "none":
		if lookErr == nil {
			t.Fatal("OVP_TEST_OPENSSL=none, but openssl is on PATH")
		}
	case "":
	default:
		t.Fatalf("unknown OVP_TEST_OPENSSL=%q", want)
	}
	return ok
}

// The openssl on PATH, as it is: with Ed25519 support the signature is
// really verified; without, a mirror install is refused (D44) and a direct
// one warns.
func TestInstallHubRealOpenSSL(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.name, func(t *testing.T) {
			k := newTestKey(t)
			installed := func(v string) string { return "installed " + archiveName(v) + ": " + string(archive(v)) }
			if !ed25519OK(t, sh) {
				g := standard(t, k)
				code, out := runDownload(t, sh, g, runOpts{mirror: true, key: k.pem})
				if _, err := exec.LookPath("openssl"); err != nil {
					wantOut(t, "no openssl, mirror", code, out, 1, msgNoOpenSSL, msgWaysOut)
				} else {
					wantOut(t, "old openssl, mirror", code, out, 1, msgNoEd25519, msgWaysOut)
				}
				t.Log(strings.TrimSpace(out))
				if os.Getenv("OVP_TEST_OPENSSL") == "" {
					t.Skip("this openssl cannot verify Ed25519; only the refusal was checked")
				}
				return
			}

			// A good signature through an honest mirror; the tag comes from
			// the API, never from the mirror.
			g := standard(t, k)
			code, out := runDownload(t, sh, g, runOpts{mirror: true, key: k.pem})
			wantOut(t, "good, mirror", code, out, 0, msgVerified, installed("1.2.0"))
			if g.apiHits != 1 {
				t.Errorf("the API was asked %d times, want 1", g.apiHits)
			}
			for _, p := range g.mirrorReq {
				if strings.Contains(p, "/repos/") || !strings.Contains(p, "/download/v1.2.0/") {
					t.Errorf("mirror asked for %s", p)
				}
			}

			// Without a mirror: straight from github.com, by tag.
			g = standard(t, k)
			code, out = runDownload(t, sh, g, runOpts{key: k.pem})
			wantOut(t, "good, no mirror", code, out, 0, msgVerified, installed("1.2.0"))
			for _, p := range g.webPaths {
				if !strings.Contains(p, "/download/v1.2.0/") {
					t.Errorf("github.com asked for %s", p)
				}
			}

			// Signed by another key.
			g = standard(t, k)
			code, out = runDownload(t, sh, g, runOpts{mirror: true, key: newTestKey(t).pem})
			wantOut(t, "other key", code, out, 1, msgMismatch)

			// SHA256SUMS changed after signing.
			g = standard(t, k)
			g.files["download/v1.2.0/SHA256SUMS"] = append(g.files["download/v1.2.0/SHA256SUMS"], []byte(strings.Repeat("0", 64)+"  x\n")...)
			code, out = runDownload(t, sh, g, runOpts{key: k.pem})
			wantOut(t, "sums changed", code, out, 1, msgMismatch)

			// D43: a mirror replays the older signed release under the new
			// tag; it does not list the version the API named.
			g = standard(t, k)
			g.mirrorFiles = map[string][]byte{}
			old := map[string][]byte{}
			addRelease(t, old, "download/v1.1.0", k, "1.1.0")
			for n, b := range old {
				g.mirrorFiles[strings.Replace(n, "v1.1.0", "v1.2.0", 1)] = b
			}
			code, out = runDownload(t, sh, g, runOpts{mirror: true, key: k.pem})
			wantOut(t, "replayed release", code, out, 1, msgVerified, "lists no "+archiveName("1.2.0"))

			// The exact name is taken even when the same SHA256SUMS lists
			// a later archive after it.
			g = standard(t, k)
			addRelease(t, g.files, "download/v1.2.0", k, "1.2.0", "1.9.0")
			code, out = runDownload(t, sh, g, runOpts{mirror: true, key: k.pem})
			wantOut(t, "later archive listed", code, out, 0, installed("1.2.0"))

			// --version pins the release when the API cannot be reached.
			g = standard(t, k)
			g.apiBody = ""
			code, out = runDownload(t, sh, g, runOpts{mirror: true, version: "1.1.0", key: k.pem})
			wantOut(t, "--version, API down, mirror", code, out, 0, msgVerified, installed("1.1.0"))
			if g.apiHits != 0 {
				t.Errorf("--version: the API was asked %d times", g.apiHits)
			}

			// Without a mirror an unreachable API falls back to the newest
			// archive of releases/latest, still signature-checked.
			g = standard(t, k)
			g.apiBody = ""
			addRelease(t, g.files, "latest/download", k, "1.2.0", "1.3.0")
			code, out = runDownload(t, sh, g, runOpts{key: k.pem})
			wantOut(t, "API down, no mirror", code, out, 0, msgVerified, installed("1.3.0"))

			// A changed archive still fails its SHA-256.
			g = standard(t, k)
			g.files["download/v1.2.0/"+archiveName("1.2.0")] = []byte("tampered")
			code, out = runDownload(t, sh, g, runOpts{mirror: true, key: k.pem})
			wantOut(t, "tampered archive", code, out, 1, msgVerified, "SHA-256 mismatch")
		})
	}
}

// The script as run: --dry-run says how the release is picked and checked,
// --version is validated, and while no release key is embedded a mirror is
// refused before anything is downloaded.
func TestInstallHubDryRun(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.name, func(t *testing.T) {
			run := func(args ...string) (int, string) {
				t.Helper()
				cmd := exec.Command(sh.argv[0], append(append(append([]string{}, sh.argv[1:]...), "install-hub.sh"), args...)...)
				cmd.Env = os.Environ()
				out, err := cmd.CombinedOutput()
				if ee, ok := err.(*exec.ExitError); ok {
					return ee.ExitCode(), string(out)
				} else if err != nil {
					t.Fatal(err)
				}
				return 0, string(out)
			}
			code, out := run("--dry-run")
			wantOut(t, "--dry-run", code, out, 0, "[dry-run] ask https://api.github.com for the latest release (never through the mirror)")
			code, out = run("--dry-run", "--version", "v1.2.0")
			wantOut(t, "--dry-run --version", code, out, 0, "[dry-run] install release v1.2.0 (--version)")
			code, out = run("--dry-run", "--version=1.2")
			wantOut(t, "--version=1.2", code, out, 1, "invalid --version: 1.2")
			// An empty version is an error, not "the latest release".
			for _, args := range [][]string{{"--version", ""}, {"--version="}, {"--version", "v"}, {"--version=v"}, {"--version"}} {
				code, out = run(append([]string{"--dry-run"}, args...)...)
				wantOut(t, strings.Join(args, " "), code, out, 1, "--version needs a value (X.Y.Z)")
			}
			code, out = run("--dry-run", "--github-mirror", "https://mirror.example/")
			if ghrelease.HasKey() {
				wantOut(t, "--github-mirror", code, out, 0, "verify SHA256SUMS.sig with the embedded release key and openssl (required with --github-mirror", "[dry-run] this host")
			} else {
				wantOut(t, "--github-mirror", code, out, 1, msgKeyNotSet)
				code, out = run("--dry-run")
				wantOut(t, "--dry-run", code, out, 0, "[dry-run] no release key is embedded in this script: SHA256SUMS.sig is not checked")
			}
		})
	}
}

// The test hook says so on stderr, so a run that inherited
// OVP_INSTALL_HUB_LIB=1 by accident (sudo -E) is visible: it installs
// nothing.
func TestInstallHubLibHookIsVisible(t *testing.T) {
	const note = "ovp-install-hub: OVP_INSTALL_HUB_LIB=1 is set: only defining functions (a test hook); nothing was done"
	for _, sh := range shells(t) {
		t.Run(sh.name, func(t *testing.T) {
			cmd := exec.Command(sh.argv[0], append(append([]string{}, sh.argv[1:]...), "install-hub.sh", "--dry-run")...)
			cmd.Env = append(os.Environ(), "OVP_INSTALL_HUB_LIB=1")
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			_ = cmd.Run() // the exit status differs between shells
			if !strings.Contains(stderr.String(), note) {
				t.Errorf("stderr lacks %q:\n%s", note, stderr.String())
			}
			if strings.Contains(stdout.String(), "[dry-run]") {
				t.Errorf("the script ran past the hook:\n%s", stdout.String())
			}
		})
	}
}

// --dry-run with --github-mirror also says whether this host's openssl
// would let the install through (D44). dry_run_openssl is what it runs once
// a release key is embedded; with the placeholder key the mirror is refused
// before that (TestInstallHubDryRun).
func TestInstallHubDryRunReportsOpenSSL(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.name, func(t *testing.T) {
			script, _ := filepath.Abs("install-hub.sh")
			run := func(path string) string {
				t.Helper()
				cmd := exec.Command(sh.argv[0], append(append([]string{}, sh.argv[1:]...), "-c",
					`. "$1"; MIRROR=https://mirror.example; TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT; dry_run_openssl`, "t", script)...)
				cmd.Env = append(os.Environ(), "OVP_INSTALL_HUB_LIB=1", "PATH="+path)
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
				return string(out)
			}
			const refuse = "[dry-run] this host would refuse: "
			for _, c := range []struct {
				name, path string
				want       []string
			}{
				{"no openssl", pathWithoutOpenSSL(t), []string{refuse + msgNoOpenSSL, msgWaysOut}},
				{"openssl fails", pathWith(t, "exit 1"), []string{refuse + msgNoEd25519, msgWaysOut}},
				{"openssl accepts anything", pathWith(t, fakeOpenSSLAcceptsAll), []string{refuse + msgNoEd25519, msgWaysOut}},
			} {
				out := run(c.path)
				for _, w := range c.want {
					if !strings.Contains(out, w) {
						t.Errorf("%s: output lacks %q:\n%s", c.name, w, out)
					}
				}
			}
			if ed25519OK(t, sh) {
				if out := run(os.Getenv("PATH")); !strings.Contains(out, "[dry-run] this host's openssl verifies Ed25519 signatures") || strings.Contains(out, "refuse") {
					t.Errorf("working openssl:\n%s", out)
				}
			}
		})
	}
}
