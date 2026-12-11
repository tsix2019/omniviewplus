package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"strings"
)

// ErrInvalidSetupCode is returned by CheckSetupCode for a missing or wrong code.
var ErrInvalidSetupCode = errors.New("auth: invalid setup code")

// setupCodeGroups and setupCodeGroupLen shape a setup code: three groups of
// four base32 characters, 60 random bits. With the login limiter allowing
// LoginMaxFailures guesses per address every LoginLockout, guessing it is
// hopeless.
const (
	setupCodeGroups   = 3
	setupCodeGroupLen = 4
)

// NewSetupCode returns a random one-time setup code such as "K7QM-2XRD-VB4N"
// (RFC 4648 base32 alphabet, upper case).
func NewSetupCode() string {
	raw := rand.Text() // 26 base32 characters, 130 random bits
	var b strings.Builder
	for i := range setupCodeGroups {
		if i > 0 {
			b.WriteByte('-')
		}
		b.WriteString(raw[i*setupCodeGroupLen : (i+1)*setupCodeGroupLen])
	}
	return b.String()
}

// NormalizeSetupCode returns code the way CheckSetupCode compares it: upper
// case, without dashes or white space, so that a code typed in lower case or
// without its dashes is accepted.
func NormalizeSetupCode(code string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '-' || r == ' ' || r == '\t' || r == '\r' || r == '\n':
			return -1
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		}
		return r
	}, code)
}

// CheckSetupCode compares the code a client sent with the one the hub
// generated, in constant time. A wrong code is a guess like a wrong
// password: it counts against the address ip in the login limiter
// ("ip:<ip>", shared with sign-ins), and while that key is locked nothing is
// compared. An empty want (no code was generated) never matches. Errors:
// *LockedError, ErrInvalidSetupCode.
func (s *Service) CheckSetupCode(ctx context.Context, given, want, ip string) error {
	keys := []string{"ip:" + ip}
	if err := s.lockedErr(ctx, keys); err != nil {
		return err
	}
	return s.verifySetupCode(ctx, keys, given, want)
}

// verifySetupCode is CheckSetupCode after the initial lockout check. Like
// verifyLogin it re-checks the lock before confirming a right code: once
// concurrent wrong codes have locked the address, an attempt in flight gets
// *LockedError, never a verdict.
func (s *Service) verifySetupCode(ctx context.Context, keys []string, given, want string) error {
	g, w := NormalizeSetupCode(given), NormalizeSetupCode(want)
	if w == "" || subtle.ConstantTimeCompare([]byte(g), []byte(w)) != 1 {
		return s.fail(ctx, keys, ErrInvalidSetupCode)
	}
	return s.lockedErr(ctx, keys)
}
