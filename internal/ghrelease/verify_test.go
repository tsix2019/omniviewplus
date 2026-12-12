package ghrelease

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func testKey(t *testing.T) (seedB64 string) {
	t.Helper()
	pubB64, seedB64, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		t.Fatal(err)
	}
	SetPublicKeyForTesting(t, ed25519.PublicKey(pub))
	return seedB64
}

func TestVerifySumsAcceptsValidSignature(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\nbb  file-b\n")
	sig, err := Sign(seed, sums)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(sig), "\n") {
		t.Fatalf("signature file must end with a newline: %q", sig)
	}
	if err := VerifySums(sums, sig); err != nil {
		t.Fatalf("VerifySums: %v", err)
	}
}

func TestVerifySumsRejectsTamperedSums(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	sig, _ := Sign(seed, sums)
	if err := VerifySums([]byte("ab  file-a\n"), sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
}

func TestVerifySumsRejectsBadSignatures(t *testing.T) {
	seed := testKey(t)
	_, otherSeed, _ := GenerateKey()
	sums := []byte("aa  file-a\n")
	wrongKey, _ := Sign(otherSeed, sums)
	good, _ := Sign(seed, sums)
	b64 := strings.TrimSuffix(string(good), "\n")
	for name, sig := range map[string][]byte{
		"wrong key":         wrongKey,
		"not base64":        []byte("!!!not base64!!!"),
		"too short":         []byte(base64.StdEncoding.EncodeToString([]byte("short"))),
		"empty":             nil,
		"embedded newline":  []byte(b64[:40] + "\n" + b64[40:] + "\n"),
		"two newlines":      []byte(b64 + "\n\n"),
		"leading space":     []byte(" " + b64 + "\n"),
		"crlf":              []byte(b64 + "\r\n"),
		"trailing garbage":  []byte(b64 + "AAAA\n"),
		"url-safe alphabet": []byte(strings.NewReplacer("+", "-", "/", "_").Replace(b64) + "\n"),
	} {
		if name == "url-safe alphabet" && !strings.ContainsAny(b64, "+/") {
			continue // nothing to swap in this signature
		}
		if err := VerifySums(sums, sig); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: got %v, want ErrBadSignature", name, err)
		}
	}
	// The exact output of Sign, with or without its trailing newline, verifies.
	for _, sig := range [][]byte{good, []byte(b64)} {
		if err := VerifySums(sums, sig); err != nil {
			t.Errorf("VerifySums(%q): %v", sig, err)
		}
	}
}

// TestVerifySumsRequiresCanonicalBase64 pins the Strict decoder: a signature
// whose last data character before "==" carries non-zero padding bits decodes
// to the same bytes in the lenient decoder, so only Strict() rejects it.
func TestVerifySumsRequiresCanonicalBase64(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	good, _ := Sign(seed, sums)
	b64 := strings.TrimSuffix(string(good), "\n")
	if len(b64) != 88 || !strings.HasSuffix(b64, "==") {
		t.Fatalf("unexpected signature encoding %q", b64)
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	i := strings.IndexByte(alphabet, b64[85])
	if i&0x0f != 0 {
		t.Fatalf("canonical encoding has padding bits set: %q", b64)
	}
	bad := b64[:85] + string(alphabet[i|1]) + "=="
	// Sanity check: the lenient decoder maps it to the same signature bytes.
	lenient, err := base64.StdEncoding.DecodeString(bad)
	canonical, _ := base64.StdEncoding.DecodeString(b64)
	if err != nil || !bytes.Equal(lenient, canonical) {
		t.Fatalf("test signature is not a non-canonical encoding of the valid one: %v", err)
	}
	for _, sig := range []string{bad, bad + "\n"} {
		if err := VerifySums(sums, []byte(sig)); !errors.Is(err, ErrBadSignature) {
			t.Errorf("VerifySums(%q) = %v, want ErrBadSignature", sig, err)
		}
	}
}

func TestVerifySumsFailsClosedWithoutKey(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	sig, _ := Sign(seed, sums)
	SetPublicKeyForTesting(t, make(ed25519.PublicKey, ed25519.PublicKeySize))
	if err := VerifySums(sums, sig); !errors.Is(err, ErrNoKey) {
		t.Fatalf("got %v, want ErrNoKey", err)
	}
}

func TestVerifySumsFailsClosedWithMalformedKey(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	sig, _ := Sign(seed, sums)
	for _, pub := range []ed25519.PublicKey{nil, make(ed25519.PublicKey, 31)} {
		SetPublicKeyForTesting(t, pub)
		if err := VerifySums(sums, sig); !errors.Is(err, ErrNoKey) {
			t.Fatalf("key len %d: got %v, want ErrNoKey", len(pub), err)
		}
	}
}

func TestEmbeddedPlaceholderKeyFailsClosed(t *testing.T) {
	if PublicKeyBase64 != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" {
		t.Skip("a real release key is embedded")
	}
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	sig, _ := Sign(seed, sums)
	SetPublicKeyForTesting(t, mustDecodeKey(PublicKeyBase64))
	if err := VerifySums(sums, sig); !errors.Is(err, ErrNoKey) {
		t.Fatalf("got %v, want ErrNoKey", err)
	}
}

func TestParseSums(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("0123456789abcdef", 4)
	got := ParseSums([]byte(h1 + "  ovp-agent_0.2.0_linux_amd64.tar.gz\n" +
		h2 + "  ovp-hub_0.2.0_windows_amd64.zip\n" +
		"garbage line\n" +
		"short  name\n\n"))
	if len(got) != 2 {
		t.Fatalf("got %d entries: %v", len(got), got)
	}
	if got["ovp-agent_0.2.0_linux_amd64.tar.gz"] != h1 {
		t.Errorf("agent hash = %q", got["ovp-agent_0.2.0_linux_amd64.tar.gz"])
	}
	if got["ovp-hub_0.2.0_windows_amd64.zip"] != h2 {
		t.Errorf("hub hash = %q", got["ovp-hub_0.2.0_windows_amd64.zip"])
	}
}

func TestParseSumsAcceptsFinalLineWithoutNewline(t *testing.T) {
	h := strings.Repeat("c", 64)
	got := ParseSums([]byte(h + "  SHA256SUMS.sig"))
	if got["SHA256SUMS.sig"] != h || len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestParseSumsIsStrict(t *testing.T) {
	h := strings.Repeat("a", 64)
	for name, line := range map[string]string{
		"uppercase hex":       strings.Repeat("A", 64) + "  file",
		"mixed case hex":      strings.Repeat("aB", 32) + "  file",
		"non-hex":             strings.Repeat("g", 64) + "  file",
		"short hash":          h[:63] + "  file",
		"long hash":           h + "a  file",
		"one space":           h + " file",
		"binary marker":       h + " *file",
		"three spaces":        h + "   file",
		"tab separator":       h + "\tfile",
		"leading space":       " " + h + "  file",
		"trailing space":      h + "  file ",
		"crlf":                h + "  file\r",
		"empty name":          h + "  ",
		"name with space":     h + "  my file",
		"slash":               h + "  dir/file",
		"absolute":            h + "  /etc/passwd",
		"backslash":           h + "  dir\\file",
		"dot-dot":             h + "  ..",
		"dot":                 h + "  .",
		"dot-dot prefix":      h + "  ../file",
		"dot-dot inside":      h + "  a..b",
		"hidden file":         h + "  .bashrc",
		"leading dash":        h + "  -rf",
		"windows drive":       h + "  C:file",
		"windows stream":      h + "  file:stream",
		"nul byte":            h + "  file\x00",
		"non-ascii":           h + "  filé",
		"over-long file name": h + "  " + strings.Repeat("x", 256),
	} {
		if got := ParseSums([]byte(line + "\n")); len(got) != 0 {
			t.Errorf("%s: %q accepted as %v", name, line, got)
		}
	}
}

func TestParseSumsDropsDuplicateNames(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("b", 64)
	h3 := strings.Repeat("c", 64)
	for name, sums := range map[string]string{
		"different hashes": h1 + "  dup.bin\n" + h2 + "  dup.bin\n" + h3 + "  other.bin\n",
		"same hash":        h1 + "  dup.bin\n" + h3 + "  other.bin\n" + h1 + "  dup.bin\n",
		"three times":      h1 + "  dup.bin\n" + h2 + "  dup.bin\n" + h1 + "  dup.bin\n" + h3 + "  other.bin\n",
	} {
		got := ParseSums([]byte(sums))
		if _, ok := got["dup.bin"]; ok {
			t.Errorf("%s: duplicated name must not be listed: %v", name, got)
		}
		if got["other.bin"] != h3 || len(got) != 1 {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestSignRejectsMalformedKey(t *testing.T) {
	if _, err := Sign("not-a-key", []byte("x")); err == nil {
		t.Fatal("expected an error for a malformed signing key")
	}
}

func TestKeyErrorsDoNotLeakSeed(t *testing.T) {
	// A 31-byte seed: valid base64 but the wrong size.
	secret := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, 31))
	_, err1 := Sign(secret, []byte("x"))
	_, err2 := PublicFromSeed(secret)
	for _, err := range []error{err1, err2} {
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("error %v must exist and must not contain the key", err)
		}
	}
}

func TestPublicFromSeedMatchesGenerateKey(t *testing.T) {
	pub, seed, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	got, err := PublicFromSeed(seed)
	if err != nil || got != pub {
		t.Fatalf("PublicFromSeed = %q, %v; want %q", got, err, pub)
	}
}

func TestPubkeySourceContainsKey(t *testing.T) {
	src := PubkeySource("QUJD")
	if !strings.Contains(src, `const PublicKeyBase64 = "QUJD"`) || !strings.HasPrefix(src, "package ghrelease\n") {
		t.Fatalf("unexpected source:\n%s", src)
	}
}

func TestPubkeySourceMatchesCommittedFile(t *testing.T) {
	src, err := os.ReadFile("pubkey.go")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.ReplaceAll(string(src), "\r\n", "\n")
	if want := PubkeySource(PublicKeyBase64); got != want {
		t.Fatalf("pubkey.go differs from PubkeySource output:\n%s\nwant:\n%s", got, want)
	}
}

func TestSetPublicKeyForTestingSwapsAndRestores(t *testing.T) {
	orig := publicKey
	pub := make(ed25519.PublicKey, ed25519.PublicKeySize)
	pub[0] = 1
	t.Run("swap", func(t *testing.T) {
		SetPublicKeyForTesting(t, pub)
		if !bytes.Equal(publicKey, pub) {
			t.Fatalf("publicKey = %x, want %x", publicKey, pub)
		}
	})
	if !bytes.Equal(publicKey, orig) {
		t.Fatalf("publicKey not restored after the subtest: %x", publicKey)
	}
}

// TestSetPublicKeyForTestingPanicsOutsideTests builds and runs a real
// (non-test) program that calls SetPublicKeyForTesting and checks that it
// panics instead of swapping the trust anchor.
func TestSetPublicKeyForTestingPanicsOutsideTests(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program with the go tool")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go tool not found in PATH")
	}
	cmd := exec.Command(goBin, "run", "./testdata/prodcall")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("program exited successfully; output:\n%s", out)
	}
	if !strings.Contains(string(out), "SetPublicKeyForTesting called outside of a test binary") {
		t.Fatalf("program did not panic with the guard message; output:\n%s", out)
	}
	if strings.Contains(string(out), "KEY SWAPPED") {
		t.Fatalf("the key was swapped in a production binary; output:\n%s", out)
	}
}

func TestHasKey(t *testing.T) {
	if PublicKeyBase64 == "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" && HasKey() {
		t.Error("HasKey() = true with the embedded placeholder key")
	}
	testKey(t)
	if !HasKey() {
		t.Error("HasKey() = false with a real key")
	}
	for _, pub := range []ed25519.PublicKey{make(ed25519.PublicKey, ed25519.PublicKeySize), nil, make(ed25519.PublicKey, 31)} {
		SetPublicKeyForTesting(t, pub)
		if HasKey() {
			t.Errorf("HasKey() = true for a %d-byte zero key", len(pub))
		}
	}
}
