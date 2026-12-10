package auth

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestHashPasswordFormatAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(h, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" || parts[1] != "600000" {
		t.Fatalf("hash = %q; want pbkdf2-sha256$600000$<salt>$<hash>", h)
	}
	if len(parts[2]) != 22 { // 16 bytes, unpadded base64
		t.Fatalf("salt %q is not 16 bytes of unpadded base64", parts[2])
	}
	if len(parts[3]) != 43 { // 32 bytes, unpadded base64
		t.Fatalf("key %q is not 32 bytes of unpadded base64", parts[3])
	}
	if !VerifyPassword(h, "correct horse battery") {
		t.Fatal("correct password rejected")
	}
	if VerifyPassword(h, "correct horse batterz") {
		t.Fatal("wrong password accepted")
	}
}

func TestHashPasswordUsesRandomSalt(t *testing.T) {
	a, _ := HashPasswordCost("same password!", 1000)
	b, _ := HashPasswordCost("same password!", 1000)
	if a == b {
		t.Fatal("two hashes of the same password are identical")
	}
	if !strings.HasPrefix(a, "pbkdf2-sha256$1000$") {
		t.Fatalf("hash = %q; want the iteration count in the string", a)
	}
	if !VerifyPassword(a, "same password!") || !VerifyPassword(b, "same password!") {
		t.Fatal("low-cost hash does not verify")
	}
}

func TestPBKDF2KnownVector(t *testing.T) {
	// PBKDF2-HMAC-SHA256, password "password", salt "salt", 4096 iterations, 32 bytes.
	// The stdlib primitive must reproduce the widely published vector. The 4-byte
	// salt is not a valid stored salt (VerifyPassword requires 16 bytes), so this
	// checks the primitive and the encoding rather than going through VerifyPassword.
	const wantHex = "c5e478d59288c841aa530db6845c4c8d962893a001ce4e11a4963873aa98134a"
	key, err := pbkdf2.Key(sha256.New, "password", []byte("salt"), 4096, 32)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(key) != wantHex {
		t.Fatalf("key = %x; want %s", key, wantHex)
	}
	if got := base64.RawStdEncoding.EncodeToString(key); got != "xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o" {
		t.Fatalf("encoded key = %s", got)
	}
}

func TestVerifyPasswordWithKnownKey(t *testing.T) {
	// A hand-assembled hash with a 16-byte salt: key computed by the stdlib, so
	// this exercises the parse and compare path with a fixed salt.
	salt := []byte("0123456789abcdef")
	key, _ := pbkdf2.Key(sha256.New, "password", salt, 4096, 32)
	enc := base64.RawStdEncoding
	h := "pbkdf2-sha256$4096$" + enc.EncodeToString(salt) + "$" + enc.EncodeToString(key)
	if !VerifyPassword(h, "password") {
		t.Fatal("assembled hash does not verify")
	}
	if VerifyPassword(h, "Password") {
		t.Fatal("assembled hash verifies with the wrong password")
	}
	// Fixed literal computed independently (Python hashlib.pbkdf2_hmac): pins the
	// stored format, including the standard base64 alphabet ('/' below).
	const fixed = "pbkdf2-sha256$4096$MDEyMzQ1Njc4OWFiY2RlZg$YV7u5lKp/hz59CfWIYUmqTet0BgHmFSyqhGHXXWYN6w"
	if !VerifyPassword(fixed, "password") {
		t.Fatal("fixed stored-format hash does not verify")
	}
	if VerifyPassword(fixed, "Password") {
		t.Fatal("fixed stored-format hash verifies with the wrong password")
	}
}

func TestVerifyPasswordRejectsMalformed(t *testing.T) {
	enc := base64.RawStdEncoding
	salt16 := []byte("0123456789abcdef")
	salt32 := []byte("0123456789abcdef0123456789abcdef")
	// Each of these hashes is internally consistent (the key really derives from
	// the password and salt), so only the length rule can reject it.
	key64, _ := pbkdf2.Key(sha256.New, "password", salt16, 1000, 64)
	key32, _ := pbkdf2.Key(sha256.New, "password", salt32, 1000, 32)
	lengthCases := []string{
		"pbkdf2-sha256$1000$" + enc.EncodeToString(salt16) + "$" + enc.EncodeToString(key64[:16]), // short key
		"pbkdf2-sha256$1000$" + enc.EncodeToString(salt16) + "$" + enc.EncodeToString(key64),      // long key
		"pbkdf2-sha256$1000$" + enc.EncodeToString(salt32) + "$" + enc.EncodeToString(key32),      // long salt
	}
	for _, bad := range lengthCases {
		if VerifyPassword(bad, "password") {
			t.Errorf("VerifyPassword(%q) = true; want false", bad)
		}
	}
	for _, bad := range []string{
		"",
		"plaintext",
		"pbkdf2-sha256$600000$onlythree",
		"pbkdf2-sha1$1000$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$0$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$abc$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$99999999999$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$1000$!!!$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$1000$c2FsdA$",
		// Wrong-length keys and salts built from really derived keys: see below.
	} {
		if VerifyPassword(bad, "password") {
			t.Errorf("VerifyPassword(%q) = true; want false", bad)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		pw   string
		want error
	}{
		{"123456789", ErrPasswordTooShort},
		{"1234567890", nil},
		{"密码密码密码密码密码", nil}, // 10 characters, 30 bytes
		{strings.Repeat("a", 256), nil},
		{strings.Repeat("a", 257), ErrPasswordTooLong},
	}
	for _, c := range cases {
		if got := ValidatePassword(c.pw); got != c.want {
			t.Errorf("ValidatePassword(%d chars) = %v; want %v", len([]rune(c.pw)), got, c.want)
		}
	}
}

func TestHashPasswordCostRejectsOutOfRange(t *testing.T) {
	for _, n := range []int{0, -1, 10_000_001} {
		h, err := HashPasswordCost("secret-password", n)
		if err == nil || h != "" {
			t.Errorf("iterations=%d: got %q, %v; want error and no hash", n, h, err)
		} else if strings.Contains(err.Error(), "secret-password") {
			t.Errorf("error leaks the password: %v", err)
		}
	}
}
