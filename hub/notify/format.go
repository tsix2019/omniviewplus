package notify

import (
	"strings"
	"unicode/utf8"
)

// Subject is the one-line headline: a bracketed tag followed by the title.
// Reports carry their own wording in the title and get no tag.
func (m Message) Subject() string {
	var tag string
	switch m.Event {
	case EventReport:
		return m.Title
	case EventResolved:
		tag = "RESOLVED"
	case EventRepeat:
		tag = strings.ToUpper(m.Severity) + ", repeat"
	case EventEscalated:
		tag = strings.ToUpper(m.Severity) + ", escalated"
	case EventTest:
		tag = "TEST"
	case EventSecurity:
		tag = "SECURITY"
	case EventDigest:
		tag = digestTag(m.Lang)
	default:
		tag = strings.ToUpper(m.Severity)
	}
	return "[" + tag + "] " + m.Title
}

// timeLabel labels the time line of the plain text: Chinese for a zh-CN
// report, English otherwise. Digests also set Lang but keep the English line
// (phase 6 item 12 covers reports only).
func (m Message) timeLabel() string {
	if m.Event == EventReport && m.Lang == "zh-CN" {
		return "时间："
	}
	return "Time: "
}

// Details is the body, device and time, one per line, without the URL.
func (m Message) Details() string {
	var b strings.Builder
	if m.Body != "" {
		b.WriteString(m.Body)
		b.WriteByte('\n')
	}
	if m.Device != "" {
		b.WriteString("Device: " + m.Device + "\n")
	}
	b.WriteString(m.timeLabel() + m.At.UTC().Format("2006-01-02 15:04:05") + " UTC")
	return b.String()
}

// Text is the full plain-text rendering used by channels without a separate title.
func (m Message) Text() string {
	s := m.Subject() + "\n" + m.Details()
	if m.URL != "" {
		s += "\n" + m.URL
	}
	return s
}

func severityRank(s string) int {
	switch s {
	case "info":
		return 1
	case "warning":
		return 2
	case "critical":
		return 3
	}
	return 0
}

// ValidSeverity reports whether s is info, warning or critical.
func ValidSeverity(s string) bool { return severityRank(s) > 0 }

// SeverityAtLeast reports whether sev passes a channel's min severity.
// An unknown or empty severity counts as info.
// An unknown or empty min passes everything (errs toward sending); callers must
// validate min_severity with ValidSeverity before storing it.
func SeverityAtLeast(sev, min string) bool {
	r := severityRank(sev)
	if r == 0 {
		r = 1
	}
	return r >= severityRank(min)
}

// truncateBytes shortens s to at most max bytes of valid UTF-8, ending in "..." when cut.
// When max is below 3 there is no room for the ellipsis and the result is empty.
func truncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max < 3 {
		return ""
	}
	cut := max - 3
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}
