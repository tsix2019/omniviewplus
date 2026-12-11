package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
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

func TestKeygenWriteFailureDoesNotPrintSeed(t *testing.T) {
	out := filepath.Join(t.TempDir(), "missing-dir", "pubkey.go")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"keygen", "-write", out}, env(nil), &stdout, &stderr); code == 0 {
		t.Fatal("expected failure writing into a missing directory")
	}
	if strings.Contains(stdout.String(), "private key") || strings.Contains(stderr.String(), "private key") {
		t.Fatalf("seed shown although keygen failed:\nstdout %q\nstderr %q", stdout.String(), stderr.String())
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
