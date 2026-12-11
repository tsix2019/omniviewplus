package auth

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The RFC 4226 / RFC 6238 test secret: ASCII "12345678901234567890".
var rfcKey = []byte("12345678901234567890")

const rfcSecretB32 = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestHOTPRFC4226Vectors(t *testing.T) {
	want := []string{"755224", "287082", "359152", "969429", "338314", "254676", "287922", "162583", "399871", "520489"}
	for counter, w := range want {
		if got := hotp(rfcKey, uint64(counter), 6); got != w {
			t.Errorf("hotp(counter=%d) = %s; want %s", counter, got, w)
		}
	}
}

func TestTOTPRFC6238Vectors(t *testing.T) {
	// RFC 6238 appendix B, SHA-1 rows (8 digits).
	cases := []struct {
		unix int64
		want string
	}{
		{59, "94287082"},
		{1111111109, "07081804"},
		{1111111111, "14050471"},
		{1234567890, "89005924"},
		{2000000000, "69279037"},
		{20000000000, "65353130"},
	}
	for _, c := range cases {
		if got := hotp(rfcKey, uint64(c.unix)/30, 8); got != c.want {
			t.Errorf("T=%d: 8-digit code = %s; want %s", c.unix, got, c.want)
		}
		// The 6-digit code is the low six digits of the same truncated value.
		got, err := TOTPCode(rfcSecretB32, time.Unix(c.unix, 0))
		if err != nil || got != c.want[2:] {
			t.Errorf("T=%d: TOTPCode = %s, %v; want %s", c.unix, got, err, c.want[2:])
		}
	}
}

func TestVerifyTOTPWindow(t *testing.T) {
	now := time.Unix(1111111109, 0) // step 37037036
	code := func(offsetSteps int64) string {
		c, _ := TOTPCode(rfcSecretB32, now.Add(time.Duration(offsetSteps)*30*time.Second))
		return c
	}
	for _, off := range []int64{-1, 0, 1} {
		if !VerifyTOTP(rfcSecretB32, code(off), now) {
			t.Errorf("code from step %+d rejected", off)
		}
	}
	for _, off := range []int64{-2, 2} {
		if VerifyTOTP(rfcSecretB32, code(off), now) {
			t.Errorf("code from step %+d accepted", off)
		}
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if VerifyTOTP(rfcSecretB32, bad, now) {
			t.Errorf("VerifyTOTP(%q) = true", bad)
		}
	}
	if VerifyTOTP("not base32 !!", code(0), now) {
		t.Error("invalid secret accepted")
	}
	// Lower-case and padded secrets are tolerated.
	if !VerifyTOTP("gezdgnbvgy3tqojqgezdgnbvgy3tqojq", code(0), now) {
		t.Error("lower-case secret rejected")
	}
}

func TestNewTOTPSecret(t *testing.T) {
	a, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewTOTPSecret()
	if a == b {
		t.Fatal("two secrets are identical")
	}
	if !regexp.MustCompile(`^[A-Z2-7]{32}$`).MatchString(a) {
		t.Fatalf("secret %q is not 32 chars of unpadded base32", a)
	}
	if _, err := TOTPCode(a, time.Unix(0, 0)); err != nil {
		t.Fatalf("generated secret does not decode: %v", err)
	}
}

func TestTOTPURI(t *testing.T) {
	u, err := url.Parse(TOTPURI(rfcSecretB32, "OmniViewPlus", "ops admin"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/OmniViewPlus:ops admin" {
		t.Fatalf("uri = %s", u)
	}
	q := u.Query()
	if q.Get("secret") != rfcSecretB32 || q.Get("issuer") != "OmniViewPlus" ||
		q.Get("algorithm") != "SHA1" || q.Get("digits") != "6" || q.Get("period") != "30" {
		t.Fatalf("query = %v", q)
	}
}

func TestRecoveryCodes(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	plain, hashes, err := NewRecoveryCodes(key)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 8 || len(hashes) != 8 {
		t.Fatalf("got %d codes, %d hashes; want 8 each", len(plain), len(hashes))
	}
	shape := regexp.MustCompile(`^[a-z2-7]{5}-[a-z2-7]{5}$`)
	seen := map[string]bool{}
	for i, c := range plain {
		if !shape.MatchString(c) {
			t.Errorf("code %q has the wrong shape", c)
		}
		if seen[c] {
			t.Errorf("duplicate code %q", c)
		}
		seen[c] = true
		if hmacRecoveryCode(key, c) != hashes[i] {
			t.Errorf("hash %d does not match its code", i)
		}
		if !strings.HasPrefix(hashes[i], recoveryHMACPrefix) || len(hashes[i]) != len(recoveryHMACPrefix)+64 {
			t.Errorf("hash %q is not HMAC-SHA256 hex with its prefix", hashes[i])
		}
		if strings.Contains(hashes[i], HashRecoveryCode(c)) {
			t.Errorf("hash %d is the bare SHA-256 of its code", i)
		}
		if hmacRecoveryCode(bytes.Repeat([]byte{8}, 32), c) == hashes[i] {
			t.Errorf("hash %d does not depend on the key", i)
		}
	}
	if HashRecoveryCode("  ABCDE-FGHIJ ") != HashRecoveryCode("abcde-fghij") {
		t.Error("HashRecoveryCode does not normalise case and spaces")
	}
	if hmacRecoveryCode(key, "  ABCDE-FGHIJ ") != hmacRecoveryCode(key, "abcde-fghij") {
		t.Error("hmacRecoveryCode does not normalise case and spaces")
	}
}

func TestTOTPRejectsShortSecrets(t *testing.T) {
	now := time.Unix(1111111109, 0)
	for _, s := range []string{"", "AA", "AAAAAAAAAAAAAAA="} { // 0, 1 and 9 bytes
		if _, err := TOTPCode(s, now); err == nil {
			t.Errorf("TOTPCode(%q) succeeded", s)
		}
		// Compute what the code would be if the secret were accepted.
		raw, _ := b32.DecodeString(strings.TrimRight(s, "="))
		if VerifyTOTP(s, hotp(raw, uint64(now.Unix())/30, 6), now) {
			t.Errorf("VerifyTOTP accepted short secret %q", s)
		}
	}
}

func TestTOTPToleratesPaddedSecret(t *testing.T) {
	now := time.Unix(1111111109, 0)
	want, _ := TOTPCode(rfcSecretB32, now)
	got, err := TOTPCode(rfcSecretB32+"====", now)
	if err != nil || got != want {
		t.Fatalf("padded secret: %s, %v; want %s", got, err, want)
	}
	if !VerifyTOTP(" "+rfcSecretB32+"==== ", want, now) {
		t.Error("padded secret rejected")
	}
}
