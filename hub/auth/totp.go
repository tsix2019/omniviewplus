package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpDigits = 6
	totpPeriod = 30 // seconds
	totpSkew   = 1  // accepted time steps before and after the current one

	// RecoveryCodeCount is the number of one-time recovery codes issued when TOTP is enabled.
	RecoveryCodeCount = 8

	// minTOTPSecretLen is the shortest accepted decoded secret (80 bits).
	minTOTPSecretLen = 10
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// hotp implements RFC 4226 with HMAC-SHA-1.
func hotp(key []byte, counter uint64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, code%mod)
}

var errWeakTOTPSecret = errors.New("auth: TOTP secret is too short")

func decodeTOTPSecret(secret string) ([]byte, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimRight(strings.TrimSpace(secret), "=")))
	if err != nil {
		return nil, err
	}
	if len(key) < minTOTPSecretLen {
		return nil, errWeakTOTPSecret
	}
	return key, nil
}

// NewTOTPSecret returns a random 160-bit secret in unpadded base32.
func NewTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return b32.EncodeToString(raw), nil
}

// TOTPCode returns the RFC 6238 code (SHA-1, 6 digits, 30 s) for time t.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	return hotp(key, uint64(t.Unix())/totpPeriod, totpDigits), nil
}

// VerifyTOTP accepts the code of the current time step and of one step either
// side. It is stateless: a verifier that must not accept a code twice uses
// matchTOTP and remembers the step (see Service.acceptTOTPStep).
func VerifyTOTP(secret, code string, now time.Time) bool {
	_, ok := matchTOTP(secret, code, now)
	return ok
}

// matchTOTP is VerifyTOTP that also returns the time step the code belongs
// to: the newest one if codes of several steps happen to be equal.
func matchTOTP(secret, code string, now time.Time) (step int64, ok bool) {
	key, err := decodeTOTPSecret(secret)
	if err != nil || len(code) != totpDigits {
		return 0, false
	}
	cur := now.Unix() / totpPeriod
	step = -1
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		if cur+d < 0 {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(hotp(key, uint64(cur+d), totpDigits)), []byte(code)) == 1 {
			step = cur + d
		}
	}
	return step, step >= 0
}

// TOTPURI builds the otpauth:// URI that authenticator apps read from a QR code.
func TOTPURI(secret, issuer, username string) string {
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + url.PathEscape(issuer+":"+username) + "?" + q.Encode()
}

// recoveryHMACPrefix marks a recovery-code hash computed with
// hmacRecoveryCode. Hashes without it are the bare SHA-256 that pre-release
// hubs stored (HashRecoveryCode).
const recoveryHMACPrefix = "hmac-sha256:"

// NewRecoveryCodes returns RecoveryCodeCount codes shaped "xxxxx-xxxxx"
// (lower-case base32, 50 bits each) and their hashes for storage, keyed
// with key (see hmacRecoveryCode).
func NewRecoveryCodes(key []byte) (plain []string, hashes []string, err error) {
	if len(key) == 0 {
		return nil, nil, errors.New("auth: no recovery-code key")
	}
	for i := 0; i < RecoveryCodeCount; i++ {
		raw := make([]byte, 10)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		s := strings.ToLower(b32.EncodeToString(raw))[:10]
		code := s[:5] + "-" + s[5:]
		plain = append(plain, code)
		hashes = append(hashes, hmacRecoveryCode(key, code))
	}
	return plain, hashes, nil
}

// normRecoveryCode trims spaces and lower-cases a recovery code.
func normRecoveryCode(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

// hmacRecoveryCode returns the stored form of a recovery code:
// recoveryHMACPrefix + hex(HMAC-SHA256(key, normalised code)). The key is
// derived from the master key, so a copy of the database alone (backups
// leave master.key out) gives nothing to brute-force offline.
func hmacRecoveryCode(key []byte, code string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(normRecoveryCode(code)))
	return recoveryHMACPrefix + hex.EncodeToString(m.Sum(nil))
}

// HashRecoveryCode normalises (trim, lower-case) and returns the SHA-256 in
// hex. This is the legacy, unkeyed format of pre-release hubs; it is only
// checked against stored hashes without recoveryHMACPrefix.
func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(normRecoveryCode(code)))
	return hex.EncodeToString(sum[:])
}

// recoveryCodeMatches reports whether stored is the hash of code: an
// HMAC'd hash under key, or, without the prefix, a legacy bare SHA-256.
func recoveryCodeMatches(key []byte, stored, code string) bool {
	if strings.HasPrefix(stored, recoveryHMACPrefix) {
		return hmac.Equal([]byte(stored), []byte(hmacRecoveryCode(key, code)))
	}
	return hmac.Equal([]byte(stored), []byte(HashRecoveryCode(code)))
}
