package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// PasswordIterations is the PBKDF2-SHA256 work factor for new hashes.
	PasswordIterations = 600000
	// MinPasswordLen and MaxPasswordLen are counted in characters (runes).
	MinPasswordLen = 10
	MaxPasswordLen = 256

	saltLen = 16
	keyLen  = 32
	scheme  = "pbkdf2-sha256"

	// minIterations and maxIterations bound the counts VerifyPassword accepts.
	minIterations = 1
	maxIterations = 10_000_000
)

var (
	ErrPasswordTooShort = errors.New("auth: password must be at least 10 characters")
	ErrPasswordTooLong  = errors.New("auth: password must be at most 256 characters")
)

// ValidatePassword enforces the length policy.
func ValidatePassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLen {
		return ErrPasswordTooShort
	}
	if n > MaxPasswordLen {
		return ErrPasswordTooLong
	}
	return nil
}

// HashPassword returns "pbkdf2-sha256$600000$<salt b64>$<hash b64>".
func HashPassword(pw string) (string, error) {
	return HashPasswordCost(pw, PasswordIterations)
}

// HashPasswordCost is HashPassword with an explicit iteration count. Tests in
// other packages use a small count to stay fast; production code must call
// HashPassword.
func HashPasswordCost(pw string, iterations int) (string, error) {
	if iterations < minIterations || iterations > maxIterations {
		return "", errors.New("auth: iteration count out of range")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, iterations, keyLen)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return scheme + "$" + strconv.Itoa(iterations) + "$" + enc.EncodeToString(salt) + "$" + enc.EncodeToString(key), nil
}

// VerifyPassword reports whether pw matches encoded. Malformed input yields false.
func VerifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != scheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < minIterations || iterations > maxIterations {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[2])
	if err != nil || len(salt) != saltLen {
		return false
	}
	want, err := enc.DecodeString(parts[3])
	if err != nil || len(want) != keyLen {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iterations, keyLen)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
