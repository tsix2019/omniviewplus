// Package display cleans text that users or agents supply and the panel and
// notifications show: names, groups, notes, reasons.
package display

import (
	"strings"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

// isBidiControl reports whether r is a Unicode bidirectional embedding,
// override or isolate control (U+202A–U+202E, U+2066–U+2069). In a name
// they can make text display reversed or reorder the text around it
// ("Trojan Source"), so a device could pose as another in a list.
func isBidiControl(r rune) bool {
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}

// StripBidi removes the bidi control characters from s.
func StripBidi(s string) string {
	if !strings.ContainsFunc(s, isBidiControl) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isBidiControl(r) {
			return -1
		}
		return r
	}, s)
}

// Clean is validate.CleanString (control characters and invalid UTF-8
// removed, at most max characters) that also removes the bidi controls.
func Clean(s string, max int) string { return StripBidi(validate.CleanString(s, max)) }
