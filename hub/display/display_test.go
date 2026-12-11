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
