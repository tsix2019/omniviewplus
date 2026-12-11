package secret

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestSealUnsealRoundTrip(t *testing.T) {
	b, err := Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte(`{"webhook":"https://example.com/hook?key=s3cret"}`)
	sealed, err := b.Seal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("s3cret")) {
		t.Fatal("sealed output contains plaintext")
	}
	again, _ := b.Seal(msg)
	if bytes.Equal(sealed, again) {
		t.Fatal("two seals of the same plaintext must differ (random nonce)")
	}
	got, err := b.Unseal(sealed)
	if err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("Unseal = %q, %v", got, err)
	}
}

func TestKeyFileIsCreatedOnceAndReused(t *testing.T) {
	dir := t.TempDir()
	b1, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "master.key")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("master.key mode = %v, want 0600", fi.Mode().Perm())
	}
	sealed, _ := b1.Seal([]byte("hello"))
	b2, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b2.Unseal(sealed); err != nil || string(got) != "hello" {
		t.Fatalf("second Open must reuse the key: %q, %v", got, err)
	}
}

func TestEnvKeyWinsAndWritesNoFile(t *testing.T) {
	dir := t.TempDir()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	b, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "master.key")); !os.IsNotExist(err) {
		t.Fatal("master.key must not be created when the env key is set")
	}
	sealed, _ := b.Seal([]byte("x"))
	other, _ := Open(t.TempDir(), "")
	if _, err := other.Unseal(sealed); err == nil {
		t.Fatal("a different key must not unseal")
	}
}

func TestRejectsBadInput(t *testing.T) {
	if _, err := Open(t.TempDir(), "not-base64!"); err == nil {
		t.Error("want error for malformed env key")
	}
	short := base64.StdEncoding.EncodeToString([]byte("too short"))
	if _, err := Open(t.TempDir(), short); err == nil {
		t.Error("want error for a key that is not 32 bytes")
	}
	b, _ := Open(t.TempDir(), "")
	if _, err := b.Unseal([]byte{1, 2, 3}); err == nil {
		t.Error("want error for truncated input")
	}
	sealed, _ := b.Seal([]byte("payload"))
	sealed[len(sealed)-1] ^= 0xff
	if _, err := b.Unseal(sealed); err == nil {
		t.Error("want error for tampered ciphertext")
	}
}

func TestLinkFailureFallsBackToExclusiveCreate(t *testing.T) {
	old := link
	link = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EPERM} }
	defer func() { link = old }()
	dir := t.TempDir()
	b1, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := b1.Seal([]byte("hi"))
	b2, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b2.Unseal(sealed); err != nil || string(got) != "hi" {
		t.Fatalf("key not persisted by fallback: %q, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(filepath.Join(dir, "master.key"))
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v", fi.Mode().Perm())
		}
	}
	left, _ := filepath.Glob(filepath.Join(dir, "master.key.tmp-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}

func TestTruncatedKeyFileIsAnErrorNotRegenerated(t *testing.T) {
	for _, content := range []string{"", "QUJD\n"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "master.key")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Open(dir, "")
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "corrupt or truncated") {
			t.Fatalf("content %q: err = %v", content, err)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Fatal("existing key file was modified")
		}
	}
}

func TestDeriveKey(t *testing.T) {
	k1 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	k2 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	a, err := Open(t.TempDir(), k1)
	if err != nil {
		t.Fatal(err)
	}
	a2, _ := Open(t.TempDir(), k1)
	b, _ := Open(t.TempDir(), k2)
	x := a.DeriveKey("purpose one")
	if len(x) != 32 {
		t.Fatalf("derived key has %d bytes, want 32", len(x))
	}
	if !bytes.Equal(x, a2.DeriveKey("purpose one")) {
		t.Fatal("the same master key and purpose derive different keys")
	}
	if bytes.Equal(x, a.DeriveKey("purpose two")) {
		t.Fatal("different purposes derive the same key")
	}
	if bytes.Equal(x, b.DeriveKey("purpose one")) {
		t.Fatal("different master keys derive the same key")
	}
	if bytes.Equal(x, bytes.Repeat([]byte{1}, 32)) {
		t.Fatal("the derived key is the master key")
	}
}
