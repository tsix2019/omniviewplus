// Package display cleans text that users or agents supply and the panel and
// notifications show: names, groups, notes, reasons.
package display

import (
	"strings"
	"unicode"
	"unicode/utf8"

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

// lineBreaks turns CRLF and lone CR into LF.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// CleanMultiline cleans multi-line text such as notes and announcements:
// line breaks are kept as \n (CRLF and CR become \n), while every other
// control character, invalid UTF-8 and the bidi controls are removed. The
// result has at most max characters, newlines included. Unlike Clean, which
// truncates before it strips the bidi controls, only the characters kept
// count toward max.
func CleanMultiline(s string, max int) string {
	if max <= 0 {
		return ""
	}
	s = lineBreaks.Replace(s)
	var b strings.Builder
	n := 0
	for i := 0; i < len(s) && n < max; {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == utf8.RuneError && size == 1 || r != '\n' && unicode.IsControl(r) || isBidiControl(r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
