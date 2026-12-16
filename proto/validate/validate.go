// Package validate checks and sanitises protocol messages that arrive from
// the network. The hub passes every inbound agent message through it before
// use; the agent does the same with probe specs sent by the hub.
package validate

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Frame limits.
const (
	MaxFrameBytes   = 1 << 20 // one WebSocket frame
	MaxSamples      = 4000    // samples in one Report
	MaxProbeResults = 500     // probe results in one Report
)

// Upgrade limits, shared by the hub (what it stores and sends) and the agent
// (what it accepts): the signed SHA256SUMS and SHA256SUMS.sig carried by
// Upgrade.sums and Upgrade.sums_sig.
const (
	MaxUpgradeSums = 64 << 10
	MaxUpgradeSig  = 128
)

// ErrInvalid is wrapped by every error this package returns. A message that
// fails validation must be dropped by the caller.
var ErrInvalid = errors.New("validate: invalid")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// CleanString removes control characters and invalid UTF-8 from s and
// truncates the result to at most max characters (Unicode code points).
// It returns "" when max <= 0.
func CleanString(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if isClean(s, max) {
		return s
	}
	var b strings.Builder
	n := 0
	for i := 0; i < len(s) && n < max; {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == utf8.RuneError && size == 1 {
			continue // invalid UTF-8 byte
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// IsBidiControl reports whether r is a Unicode bidirectional embedding,
// override or isolate control (U+202A–U+202E, U+2066–U+2069). In a name
// they can make text display reversed or reorder the text around it
// ("Trojan Source"), so a device could pose as another in a list. The hub
// (hub/display) and the agent (lease host names) strip the same set.
func IsBidiControl(r rune) bool {
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}

// isClean reports whether CleanString(s, max) would return s unchanged.
func isClean(s string, max int) bool {
	n := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == utf8.RuneError && size == 1 || unicode.IsControl(r) {
			return false
		}
		n++
		if n > max {
			return false
		}
	}
	return true
}

// MetricName reports whether s matches ^[a-z][a-z0-9_.]{0,63}$.
func MetricName(s string) bool {
	if len(s) < 1 || len(s) > 64 {
		return false
	}
	if s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
