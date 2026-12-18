package ghrelease

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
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
	ghreleasetest.SetPublicKey(t, ed25519.PublicKey(pub))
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
	ghreleasetest.SetPublicKey(t, make(ed25519.PublicKey, ed25519.PublicKeySize))
	if err := VerifySums(sums, sig); !errors.Is(err, ErrNoKey) {
		t.Fatalf("got %v, want ErrNoKey", err)
	}
}

func TestVerifySumsFailsClosedWithMalformedKey(t *testing.T) {
	seed := testKey(t)
	sums := []byte("aa  file-a\n")
	sig, _ := Sign(seed, sums)
	for _, pub := range []ed25519.PublicKey{nil, make(ed25519.PublicKey, 31)} {
		ghreleasetest.SetPublicKey(t, pub)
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
	ghreleasetest.SetPublicKey(t, mustDecodeKey(PublicKeyBase64))
	if err := VerifySums(sums, sig); !errors.Is(err, ErrNoKey) {
		t.Fatalf("got %v, want ErrNoKey", err)
	}
}

// testdata/sums-vectors.json is shared with the mobile app's SHA256SUMS
// parser, so both implementations are held to the same cases.
func TestParseSumsSharedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/sums-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Parse []struct {
			Name string            `json:"name"`
			Sums string            `json:"sums"`
			Want map[string]string `json:"want"`
		} `json:"parse"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Parse) == 0 {
		t.Fatal("sums-vectors.json has no cases")
	}
	for _, c := range f.Parse {
		got := ParseSums([]byte(c.Sums))
		if len(got) != len(c.Want) {
			t.Errorf("%s: got %v, want %v", c.Name, got, c.Want)
			continue
		}
		for k, v := range c.Want {
			if got[k] != v {
				t.Errorf("%s: got %v, want %v", c.Name, got, c.Want)
				break
			}
		}
	}
}

// The "signature" cases of testdata/sums-vectors.json pin the SHA256SUMS.sig
// format (one trailing "\n" at most, exactly 88 characters, strict base64)
// and the Ed25519 rules (canonical S, cofactorless check) for both VerifySums
// and the mobile app's verifySumsSignature. want is "ok", "bad_signature" or
// "no_key"; key is the base64 public key, and a key that does not decode is
// installed as nil.
func TestVerifySumsSharedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/sums-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Signature []struct {
			Name string `json:"name"`
			Key  string `json:"key"`
			Sums string `json:"sums"`
			Sig  string `json:"sig"`
			Want string `json:"want"`
		} `json:"signature"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Signature) == 0 {
		t.Fatal("sums-vectors.json has no signature cases")
	}
	wantErr := map[string]error{"ok": nil, "bad_signature": ErrBadSignature, "no_key": ErrNoKey}
	for _, c := range f.Signature {
		want, known := wantErr[c.Want]
		if !known {
			t.Fatalf("%s: unknown want %q", c.Name, c.Want)
		}
		pub, err := base64.StdEncoding.DecodeString(c.Key)
		if err != nil {
			pub = nil
		}
		ghreleasetest.SetPublicKey(t, ed25519.PublicKey(pub))
		if err := VerifySums([]byte(c.Sums), []byte(c.Sig)); !errors.Is(err, want) || (want == nil && err != nil) {
			t.Errorf("%s: VerifySums = %v, want %v", c.Name, err, want)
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
	if !strings.Contains(src, `const PublicKeyBase64 = "QUJD"`) || !strings.HasPrefix(src, "//go:build !ovp_devkey\n\npackage ghrelease\n") {
		t.Fatalf("unexpected source:\n%s", src)
	}
}

func TestPubkeySourceMatchesCommittedFile(t *testing.T) {
	if PublicKeyBase64 == "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" {
		t.Skip("built with ovp_devkey: pubkey.go is not compiled in")
	}
	src, err := os.ReadFile("pubkey.go")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.ReplaceAll(string(src), "\r\n", "\n")
	if want := PubkeySource(PublicKeyBase64); got != want {
		t.Fatalf("pubkey.go differs from PubkeySource output:\n%s\nwant:\n%s", got, want)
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
		ghreleasetest.SetPublicKey(t, pub)
		if HasKey() {
			t.Errorf("HasKey() = true for a %d-byte zero key", len(pub))
		}
	}
}
