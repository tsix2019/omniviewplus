// Package display cleans text that users or agents supply and the panel and
// notifications show: names, groups, notes, reasons.
package display

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

// StripBidi removes the bidi control characters (validate.IsBidiControl)
// from s.
func StripBidi(s string) string {
	if !strings.ContainsFunc(s, validate.IsBidiControl) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if validate.IsBidiControl(r) {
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
		if r == utf8.RuneError && size == 1 || r != '\n' && unicode.IsControl(r) || validate.IsBidiControl(r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
