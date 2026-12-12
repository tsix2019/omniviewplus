package statuspage

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// wellFormed fails the test unless svg parses as XML.
func wellFormed(t *testing.T, svg []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(svg))
	for {
		if _, err := dec.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("badge is not well-formed XML: %v\n%s", err, svg)
		}
	}
}

var widthRe = regexp.MustCompile(`^<svg xmlns="http://www.w3.org/2000/svg" width="(\d+)" height="20"`)

func badgeWidth(t *testing.T, svg []byte) int {
	t.Helper()
	m := widthRe.FindSubmatch(svg)
	if m == nil {
		t.Fatalf("no width in %s", svg)
	}
	w, _ := strconv.Atoi(string(m[1]))
	return w
}

// badgeTexts returns the character data of every <title> and <text>
// element and the aria-label attribute, as an XML parser sees them.
func badgeTexts(t *testing.T, svg []byte) []string {
	t.Helper()
	var out []string
	dec := xml.NewDecoder(bytes.NewReader(svg))
	in := ""
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("badge is not well-formed XML: %v\n%s", err, svg)
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			in = tok.Name.Local
			for _, a := range tok.Attr {
				if a.Name.Local == "aria-label" {
					out = append(out, a.Value)
				}
			}
		case xml.EndElement:
			in = ""
		case xml.CharData:
			if in == "title" || in == "text" {
				out = append(out, string(tok))
			}
		}
	}
}

func TestBadgeSVG(t *testing.T) {
	cases := []struct {
		status, color string
	}{
		{StatusUp, "#2da44e"}, {StatusDown, "#cf222e"}, {StatusDegraded, "#bf8700"}, {StatusUnknown, "#6e7781"},
	}
	for _, tc := range cases {
		t.Run(tc.status, func(t *testing.T) {
			svg := badgeSVG("Public API", tc.status)
			wellFormed(t, svg)
			s := string(svg)
			for _, want := range []string{">Public API</text>", ">" + tc.status + "</text>", `fill="` + tc.color + `"`} {
				if !strings.Contains(s, want) {
					t.Errorf("badge lacks %q:\n%s", want, s)
				}
			}
		})
	}
}

func TestBadgeSVGEscapesLabel(t *testing.T) {
	svg := badgeSVG(`<script>alert("x")</script> & co`, StatusUp)
	wellFormed(t, svg)
	if strings.Contains(string(svg), "<script>") {
		t.Fatalf("label was not escaped:\n%s", svg)
	}
	if !strings.Contains(string(svg), "&lt;script&gt;") {
		t.Fatalf("escaped label missing:\n%s", svg)
	}
}

func TestBadgeSVGUnknownStatusAndLongLabel(t *testing.T) {
	svg := string(badgeSVG("x", "exploded"))
	if !strings.Contains(svg, ">unknown</text>") || !strings.Contains(svg, "#6e7781") {
		t.Errorf("unrecognised status not drawn as unknown:\n%s", svg)
	}

	long := strings.Repeat("a", 60)
	svg = string(badgeSVG(long, StatusUp))
	if strings.Contains(svg, long) || !strings.Contains(svg, strings.Repeat("a", 39)+"…</text>") {
		t.Errorf("long label not truncated to 40 characters:\n%s", svg)
	}
}

func TestBadgeSVGWidth(t *testing.T) {
	short := badgeWidth(t, badgeSVG("API", StatusUp))
	longer := badgeWidth(t, badgeSVG("Public API gateway", StatusUp))
	cjk := badgeWidth(t, badgeSVG("接口", StatusUp))
	latin := badgeWidth(t, badgeSVG("ab", StatusUp))
	if longer <= short {
		t.Errorf("width does not grow with the label: %d vs %d", short, longer)
	}
	if cjk <= latin {
		t.Errorf("CJK label is not wider than a Latin label of equal length: %d vs %d", cjk, latin)
	}
	wellFormed(t, badgeSVG("接口", StatusDegraded))
}

// TestBadgeSVGHostileLabels: the badge is served without authentication,
// so whatever the label holds, the SVG stays well-formed XML, carries no
// markup of its own and keeps the label as text only (A13-1, D2).
func TestBadgeSVGHostileLabels(t *testing.T) {
	cases := []struct {
		name, label, want string
	}{
		{"script", `<script>alert(1)</script>`, `<script>alert(1)</script>`},
		{"quotes", `a" onload="alert(1)`, `a" onload="alert(1)`},
		{"apostrophe", `it's`, `it's`},
		{"ampersand", `R&D &amp; &#x3c; ]]>`, `R&D &amp; &#x3c; ]]>`},
		{"cdata", `<![CDATA[x]]>`, `<![CDATA[x]]>`},
		{"entity", `<!ENTITY x "y">&x;`, `<!ENTITY x "y">&x;`},
		// U+FFFE and U+FFFF are not XML characters: html.EscapeString
		// passes them and the badge stops parsing.
		{"noncharacter", "a\uFFFEb\uFFFFc", "a\uFFFDb\uFFFDc"},
		{"control", "a\x01b\x00c\x1bd", "abcd"},
		{"newline", "a\nb\r\tc", "abc"},
		{"bidi", "Pay\u202Egnp.exe\u2066\u2069", "Paygnp.exe"},
		{"invalid utf-8", "a\xffb\xc0", "ab"},
		{"surrogate half", string([]byte{'a', 0xed, 0xa0, 0x80, 'b'}), "ab"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svg := badgeSVG(tc.label, StatusDown)
			texts := badgeTexts(t, svg) // also proves well-formedness
			want := []string{tc.want + ": down", tc.want + ": down", tc.want, "down"}
			if strings.Join(texts, "|") != strings.Join(want, "|") {
				t.Errorf("badge text = %q, want %q\n%s", texts, want, svg)
			}
			for _, bad := range []string{"<script", `onload="`, "<!", "\uFFFE", "\u202E"} {
				if strings.Contains(string(svg), bad) {
					t.Errorf("badge carries %q:\n%s", bad, svg)
				}
			}
			if got := strings.Count(string(svg), "<text "); got != 2 {
				t.Errorf("badge has %d <text> elements, want 2:\n%s", got, svg)
			}
		})
	}
}

// TestBadgeSVGWidthIsBounded: an over-long label is cut to 40 characters
// before it is measured or written, so neither the width nor the size of
// the SVG grows with it.
func TestBadgeSVGWidthIsBounded(t *testing.T) {
	maxWidth := badgeMaxLabel*11 + 10 + badgeTextWidth(StatusDegraded)
	for _, label := range []string{
		strings.Repeat("接", 100000),
		strings.Repeat("W", 100000),
		strings.Repeat("&", 100000), // every character escapes to 5 bytes
		strings.Repeat("\u202E", 1000) + strings.Repeat("接", 100),
	} {
		for _, status := range []string{StatusUp, StatusDown, StatusDegraded, StatusUnknown, strings.Repeat("x", 1000)} {
			svg := badgeSVG(label, status)
			wellFormed(t, svg)
			if w := badgeWidth(t, svg); w > maxWidth {
				t.Errorf("badge width %d > %d for a %d-byte label", w, maxWidth, len(label))
			}
			if len(svg) > 2048 {
				t.Errorf("badge is %d bytes for a %d-byte label", len(svg), len(label))
			}
		}
	}
	if w := badgeWidth(t, badgeSVG(strings.Repeat("接", 40), StatusDegraded)); w != maxWidth {
		t.Errorf("widest badge = %d, want the bound %d to be reachable", w, maxWidth)
	}
	if w := badgeWidth(t, badgeSVG("", StatusUp)); w != 10+badgeTextWidth(StatusUp) {
		t.Errorf("empty label badge width = %d", w)
	}
}

// A badge file name is the item index in canonical form: one name per badge.
func TestBadgeIndex(t *testing.T) {
	good := map[string]int{"0.svg": 0, "7.svg": 7, "10.svg": 10, "9999.svg": 9999}
	for file, want := range good {
		if got, ok := badgeIndex(file); !ok || got != want {
			t.Errorf("badgeIndex(%q) = %d, %v; want %d, true", file, got, ok, want)
		}
	}
	for _, file := range []string{"00.svg", "01.svg", "007.svg", "0000.svg", "10000.svg", "+1.svg", "-1.svg", ".svg", "1", "1.png", "1 .svg", "a.svg"} {
		if got, ok := badgeIndex(file); ok {
			t.Errorf("badgeIndex(%q) = %d, true; want false", file, got)
		}
	}
}
