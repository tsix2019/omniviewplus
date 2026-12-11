package statuspage

import (
	"encoding/xml"
	"fmt"
	"math"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/display"
)

const badgeMaxLabel = 40

var badgeColors = map[string]string{
	StatusUp:       "#2da44e",
	StatusDown:     "#cf222e",
	StatusDegraded: "#bf8700",
	StatusUnknown:  "#6e7781",
}

// badgeTextWidth estimates the rendered width of s at 11px plus 5px of
// padding on each side. CJK and other wide runes count as 11px.
func badgeTextWidth(s string) int {
	w := 0.0
	for _, r := range s {
		if r >= 0x2E80 {
			w += 11
		} else {
			w += 6.6
		}
	}
	return int(math.Ceil(w)) + 10
}

// badgeLabel cleans label (control characters, invalid UTF-8 and bidi
// controls removed, D2) and cuts it to badgeMaxLabel characters with an
// ellipsis. The names are cleaned when they are stored already (and again
// by buildView); this is defence in depth for the only SVG the hub
// generates.
//
// display.Clean caps the text at 4*badgeMaxLabel characters before it
// strips the bidi controls, and those count toward the cap: a label padded
// with bidi controls can come out shorter than badgeMaxLabel, or empty.
// That only affects labels that bypassed cleanLine, which strips bidi
// first. Control characters and invalid UTF-8 are skipped without
// counting, so the scan is linear in the label, which is at most
// maxItemName characters after cleanLine.
func badgeLabel(label string) string {
	label = display.Clean(label, 4*badgeMaxLabel)
	if r := []rune(label); len(r) > badgeMaxLabel {
		label = string(r[:badgeMaxLabel-1]) + "…"
	}
	return label
}

// xmlText escapes s for XML character data and attribute values: & < > " '
// become references, and characters that XML does not allow (U+FFFE, most
// C0 controls, invalid UTF-8) become U+FFFD (A13-1).
func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // a strings.Builder never fails
	return b.String()
}

// badgeSVG renders a two-part status badge: the label on a dark
// background, the status on a colour. An unrecognised status is drawn as
// unknown.
func badgeSVG(label, status string) []byte {
	label = badgeLabel(label)
	color, ok := badgeColors[status]
	if !ok {
		status, color = StatusUnknown, badgeColors[StatusUnknown]
	}
	lw, sw := badgeTextWidth(label), badgeTextWidth(status)
	total := lw + sw
	el, es := xmlText(label), xmlText(status)

	return []byte(fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s">`+
			`<title>%s: %s</title>`+
			`<clipPath id="r"><rect width="%d" height="20" rx="3"/></clipPath>`+
			`<g clip-path="url(#r)">`+
			`<rect width="%d" height="20" fill="#555"/>`+
			`<rect x="%d" width="%d" height="20" fill="%s"/>`+
			`</g>`+
			`<g fill="#fff" text-anchor="middle" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" font-size="11">`+
			`<text x="%.1f" y="14">%s</text>`+
			`<text x="%.1f" y="14">%s</text>`+
			`</g></svg>`,
		total, el, es,
		el, es,
		total,
		lw,
		lw, sw, color,
		float64(lw)/2, el,
		float64(lw)+float64(sw)/2, es,
	))
}
