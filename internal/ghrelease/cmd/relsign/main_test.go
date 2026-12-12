package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestKeygenWritesPubkeyFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pubkey.go")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"keygen", "-write", out}, env(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	src, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "const PublicKeyBase64 = ") {
		t.Fatalf("pubkey file not written correctly:\n%s", src)
	}
	if !strings.Contains(stdout.String(), "private key (store as the OVP_RELEASE_SIGNING_KEY secret, never commit):") {
		t.Fatalf("stdout must show the private key once:\n%s", stdout.String())
	}
}

// TestKeygenShowsSeedOnlyOnStdout checks that the private seed appears exactly
// once, on stdout, and never in the written pubkey.go or on stderr.
func TestKeygenShowsSeedOnlyOnStdout(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pubkey.go")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"keygen", "-write", out}, env(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	const prefix = "private key (store as the OVP_RELEASE_SIGNING_KEY secret, never commit): "
	var seed, pub string
	for _, line := range strings.Split(stdout.String(), "\n") {
		if s, ok := strings.CutPrefix(line, prefix); ok {
			seed = s
		}
		if s, ok := strings.CutPrefix(line, "public key: "); ok {
			pub = s
		}
	}
	if seed == "" || pub == "" {
		t.Fatalf("missing key lines:\n%s", stdout.String())
	}
	if got, err := ghrelease.PublicFromSeed(seed); err != nil || got != pub {
		t.Fatalf("printed seed does not match printed public key: %q, %v", got, err)
	}
	if n := strings.Count(stdout.String(), seed); n != 1 {
		t.Fatalf("seed printed %d times", n)
	}
	src, _ := os.ReadFile(out)
	if strings.Contains(string(src), seed) || strings.Contains(stderr.String(), seed) {
		t.Fatal("seed leaked into pubkey.go or stderr")
	}
	if string(src) != ghrelease.PubkeySource(pub) {
		t.Fatalf("pubkey.go = %q", src)
	}
}

// TestKeygenWriteFailureAfterSeedShown: the seed is printed before pubkey.go
// is written, so a write failure is reported but never repeats the seed.
func TestKeygenWriteFailureAfterSeedShown(t *testing.T) {
	out := filepath.Join(t.TempDir(), "missing-dir", "pubkey.go")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"keygen", "-write", out}, env(nil), &stdout, &stderr); code != 1 {
		t.Fatalf("exit %d, want 1 when pubkey.go cannot be written", code)
	}
	if !strings.Contains(stdout.String(), "private key") {
		t.Fatalf("seed must be shown before pubkey.go is written:\n%s", stdout.String())
	}
	if strings.Contains(stderr.String(), "private key") || strings.Contains(stderr.String(), seedFrom(t, stdout.String())) {
		t.Fatalf("stderr repeats the seed: %q", stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("stdout closed") }

// TestKeygenPrintFailureWritesNothing: if the seed cannot be shown, the key
// pair is discarded and pubkey.go is not written.
func TestKeygenPrintFailureWritesNothing(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pubkey.go")
	var stderr bytes.Buffer
	if code := run([]string{"keygen", "-write", out}, env(nil), failingWriter{}, &stderr); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if _, err := os.Stat(out); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("pubkey.go written although the seed could not be shown: %v", err)
	}
	if !strings.Contains(stderr.String(), "stdout closed") {
		t.Fatalf("stderr %q does not report the print error", stderr.String())
	}
}

func seedFrom(t *testing.T, stdout string) string {
	t.Helper()
	const prefix = "private key (store as the OVP_RELEASE_SIGNING_KEY secret, never commit): "
	for _, line := range strings.Split(stdout, "\n") {
		if s, ok := strings.CutPrefix(line, prefix); ok && s != "" {
			return s
		}
	}
	t.Fatalf("no private key line in %q", stdout)
	return ""
}

func TestArgumentChecks(t *testing.T) {
	_, seed, _ := ghrelease.GenerateKey()
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	sums := []byte("aa  f\n")
	os.WriteFile(in, sums, 0o644)
	sig := in + ".sig"
	// Other spellings of, and a hard link to, the input file.
	dotted := dir + string(filepath.Separator) + "." + string(filepath.Separator) + "SHA256SUMS"
	link := filepath.Join(dir, "alias")
	if err := os.Link(in, link); err != nil {
		t.Fatalf("hard link: %v", err)
	}
	for name, args := range map[string][]string{
		"sign stray arg":      {"sign", "-in", in, "-out", sig, "extra"},
		"sign missing -in":    {"sign", "-out", sig},
		"sign missing -out":   {"sign", "-in", in},
		"sign -out == -in":    {"sign", "-in", in, "-out", in},
		"sign -out aliases":   {"sign", "-in", in, "-out", dotted},
		"sign -out hard link": {"sign", "-in", in, "-out", link},
		"verify stray arg":    {"verify", "-in", in, "-sig", sig, "extra"},
		"verify missing -in":  {"verify", "-sig", sig},
		"verify missing sig":  {"verify", "-in", in},
	} {
		var stdout, stderr bytes.Buffer
		code := run(args, env(map[string]string{"OVP_RELEASE_SIGNING_KEY": seed}), &stdout, &stderr)
		if code != 2 || stderr.Len() == 0 {
			t.Errorf("%s: exit %d, stderr %q; want usage error (exit 2)", name, code, stderr.String())
		}
		if got, _ := os.ReadFile(in); !bytes.Equal(got, sums) {
			t.Fatalf("%s: %s was modified", name, in)
		}
		if _, err := os.Stat(sig); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: signature written despite the usage error", name)
		}
	}
}

func TestSignRequiresKey(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(in, []byte("aa  f\n"), 0o644)
	var stdout, stderr bytes.Buffer
	code := run([]string{"sign", "-in", in, "-out", in + ".sig"}, env(nil), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "OVP_RELEASE_SIGNING_KEY") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestSignWritesSignatureFile(t *testing.T) {
	_, seed, err := ghrelease.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	sums := []byte("aa  f\n")
	os.WriteFile(in, sums, 0o644)
	var stdout, stderr bytes.Buffer
	code := run([]string{"sign", "-in", in, "-out", in + ".sig"},
		env(map[string]string{"OVP_RELEASE_SIGNING_KEY": seed}), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(in + ".sig")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ghrelease.Sign(seed, sums)
	if !bytes.Equal(got, want) {
		t.Fatalf("signature file = %q, want %q", got, want)
	}
	if strings.Contains(stdout.String()+stderr.String(), seed) {
		t.Fatal("sign printed the seed")
	}
}

// TestErrorsDoNotLeakKey runs every command that reads the key with a
// malformed and with a well-formed (but unknown) key and checks that the key
// never appears in the output.
func TestErrorsDoNotLeakKey(t *testing.T) {
	_, good, _ := ghrelease.GenerateKey()
	malformed := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, 31))
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(in, []byte("aa  f\n"), 0o644)
	for _, key := range []string{good, malformed, "not base64 !!"} {
		for _, args := range [][]string{
			{"check"},
			{"sign", "-in", in, "-out", filepath.Join(dir, "missing", "x.sig")},
			{"sign", "-in", filepath.Join(dir, "missing"), "-out", in + ".sig"},
			{"sign", "-in", in, "-out", in + ".sig"},
		} {
			var stdout, stderr bytes.Buffer
			run(args, env(map[string]string{"OVP_RELEASE_SIGNING_KEY": key}), &stdout, &stderr)
			if strings.Contains(stdout.String()+stderr.String(), key) {
				t.Errorf("%v with key %q: key leaked:\nstdout %q\nstderr %q", args, key, stdout.String(), stderr.String())
			}
		}
	}
}

func TestCheckRequiresKey(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"check"}, env(nil), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "OVP_RELEASE_SIGNING_KEY is not set") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestCheckDetectsKeyMismatch(t *testing.T) {
	_, seed, _ := ghrelease.GenerateKey()
	var stdout, stderr bytes.Buffer
	code := run([]string{"check"}, env(map[string]string{"OVP_RELEASE_SIGNING_KEY": seed}), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "does not match") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestVerifySucceedsWithMatchingKey(t *testing.T) {
	pubB64, seed, err := ghrelease.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := base64.StdEncoding.DecodeString(pubB64)
	ghreleasetest.SetPublicKey(t, ed25519.PublicKey(pub))
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	sums := []byte("aa  f\n")
	os.WriteFile(in, sums, 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"sign", "-in", in, "-out", in + ".sig"},
		env(map[string]string{"OVP_RELEASE_SIGNING_KEY": seed}), &stdout, &stderr); code != 0 {
		t.Fatalf("sign: exit %d: %s", code, stderr.String())
	}
	if code := run([]string{"verify", "-in", in, "-sig", in + ".sig"}, env(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("verify: exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "signature OK") {
		t.Fatalf("stdout %q", stdout.String())
	}
	// A modified file no longer verifies.
	os.WriteFile(in, []byte("ab  f\n"), 0o644)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"verify", "-in", in, "-sig", in + ".sig"}, env(nil), &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "signature is invalid") {
		t.Fatalf("tampered verify: exit %d, stderr %q", code, stderr.String())
	}
}

func TestCheckKey(t *testing.T) {
	pub, seed, _ := ghrelease.GenerateKey()
	otherPub, _, _ := ghrelease.GenerateKey()
	if err := checkKey(seed, pub); err != nil {
		t.Fatalf("matching key: %v", err)
	}
	if err := checkKey(seed, otherPub); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatched key: %v", err)
	}
	if err := checkKey("", pub); err == nil || !strings.Contains(err.Error(), "OVP_RELEASE_SIGNING_KEY is not set") {
		t.Fatalf("empty key: %v", err)
	}
	for _, err := range []error{checkKey(seed, otherPub), checkKey(seed+"x", pub)} {
		if err == nil || strings.Contains(err.Error(), seed) {
			t.Fatalf("error %v must exist and must not contain the seed", err)
		}
	}
}

func TestVerifyFailsClosedWithPlaceholderKey(t *testing.T) {
	if ghrelease.PublicKeyBase64 != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" {
		t.Skip("a real release key is embedded")
	}
	_, seed, _ := ghrelease.GenerateKey()
	dir := t.TempDir()
	in := filepath.Join(dir, "SHA256SUMS")
	sums := []byte("aa  f\n")
	os.WriteFile(in, sums, 0o644)
	sig, _ := ghrelease.Sign(seed, sums)
	os.WriteFile(in+".sig", sig, 0o644)
	var stdout, stderr bytes.Buffer
	code := run([]string{"verify", "-in", in, "-sig", in + ".sig"}, env(nil), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "no release public key") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"bogus"}, env(nil), &stdout, &stderr); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

// pem prints the embedded public key as the SubjectPublicKeyInfo PEM that
// deploy/install-hub.sh embeds between its key markers.
func TestPemPrintsEmbeddedKey(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"pem"}, env(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	block, rest := pem.Decode(stdout.Bytes())
	if block == nil || block.Type != "PUBLIC KEY" || len(rest) != 0 {
		t.Fatalf("not one PUBLIC KEY block:\n%s", stdout.String())
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := base64.StdEncoding.DecodeString(ghrelease.PublicKeyBase64)
	if pub, ok := key.(ed25519.PublicKey); !ok || !bytes.Equal(pub, want) {
		t.Fatalf("pem printed %v, want the embedded key", key)
	}
	if code := run([]string{"pem", "extra"}, env(nil), &stdout, &stderr); code != 2 {
		t.Errorf("pem with an argument: exit %d, want 2", code)
	}
}

// publicKeyPEM refuses anything but a base64 Ed25519 public key.
func TestPublicKeyPEMRejectsBadKeys(t *testing.T) {
	for name, key := range map[string]string{
		"bad base64":   "not base64!",
		"31 bytes":     base64.StdEncoding.EncodeToString(make([]byte, ed25519.PublicKeySize-1)),
		"33 bytes":     base64.StdEncoding.EncodeToString(make([]byte, ed25519.PublicKeySize+1)),
		"empty":        "",
		"private seed": base64.StdEncoding.EncodeToString(make([]byte, ed25519.PrivateKeySize)),
	} {
		if out, err := publicKeyPEM(key); err == nil || out != "" {
			t.Errorf("%s: got %q, %v; want an error", name, out, err)
		}
	}
	if out, err := publicKeyPEM(base64.StdEncoding.EncodeToString(make([]byte, ed25519.PublicKeySize))); err != nil ||
		out != "-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n-----END PUBLIC KEY-----\n" {
		t.Errorf("the all-zero key: got %q, %v", out, err)
	}
}
