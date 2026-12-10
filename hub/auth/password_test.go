package auth

import (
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

func TestVerifyPasswordKnownVector(t *testing.T) {
	// PBKDF2-HMAC-SHA256, password "password", salt "salt", 4096 iterations, 32 bytes.
	// Expected key c5e478d59288c841aa530db6845c4c8d962893a001ce4e11a4963873aa98134a
	// (the widely published RFC 6070-style SHA-256 vector), encoded as unpadded base64.
	const encoded = "pbkdf2-sha256$4096$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o"
	if !VerifyPassword(encoded, "password") {
		t.Fatal("known vector does not verify")
	}
	if VerifyPassword(encoded, "Password") {
		t.Fatal("known vector verifies with the wrong password")
	}
}

func TestVerifyPasswordRejectsMalformed(t *testing.T) {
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
