package display

import "testing"

func TestStripBidi(t *testing.T) {
	cases := map[string]string{
		"web-1":                                "web-1",
		"\u202Eexe.txt":                        "exe.txt", // RIGHT-TO-LEFT OVERRIDE
		"a\u202Ab\u202Bc\u202Cd\u202De":        "abcde",   // embeddings, pop, overrides
		"\u2066x\u2067y\u2068z\u2069":          "xyz",     // isolates
		"服务器-١":                                "服务器-١",
		"\u200Bzero-width":                     "\u200Bzero-width", // not a bidi control
		"\u2065\u206A edge of the ranges kept": "\u2065\u206A edge of the ranges kept",
	}
	for in, want := range cases {
		if got := StripBidi(in); got != want {
			t.Errorf("StripBidi(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a\x00b\u202Ec\td", 10); got != "abcd" {
		t.Errorf("Clean = %q, want control and bidi characters removed", got)
	}
	if got := Clean("abcdef", 3); got != "abc" {
		t.Errorf("Clean = %q, want truncation to 3 characters", got)
	}
}

func TestCleanMultiline(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"line1\nline2", 100, "line1\nline2"},
		{"a\r\nb\rc", 100, "a\nb\nc"},             // CRLF and lone CR become LF
		{"x\u202Ey\u2066z", 100, "xyz"},           // bidi controls removed
		{"t\tab\x00\x07\x1b[31m", 100, "tab[31m"}, // other control characters removed
		{"bad\xffutf8", 100, "badutf8"},           // invalid UTF-8 removed
		{"\u0085next line", 100, "next line"},     // C1 controls removed
		{"abc\ndef", 5, "abc\nd"},                 // a kept newline counts as a character
		{"日本語\n語", 3, "日本語"},                      // truncation counts characters, not bytes
		{"a\u202Eb", 2, "ab"},                     // removed characters do not count toward max
		{"anything", 0, ""},
	}
	for _, c := range cases {
		if got := CleanMultiline(c.in, c.max); got != c.want {
			t.Errorf("CleanMultiline(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}
