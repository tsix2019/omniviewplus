package notify

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// DigestPeriods are the merge periods a channel may use, in seconds; 0
// sends every message at once (phase 6 spec, section 3.1). The web form
// offers the same list.
var DigestPeriods = []int{0, 60, 300, 900, 1800}

// ValidDigestSec reports whether sec is one of DigestPeriods.
func ValidDigestSec(sec int) bool { return slices.Contains(DigestPeriods, sec) }

const (
	// digestLines bounds the alerts listed in a digest or a rate-limit summary.
	digestLines = 20
	// maxDigestItems bounds the alerts one open digest keeps in memory;
	// past it only the count grows.
	maxDigestItems = 1000
	// langZH is the install.locale of a Chinese hub. Every other value
	// means English (user decision 5).
	langZH = "zh-CN"
)

// langOf maps install.locale to the language of hub-written summaries.
func langOf(installLocale string) string {
	if installLocale == langZH {
		return langZH
	}
	return "en"
}

// digestItem is one alert notification waiting in a channel's digest.
type digestItem struct {
	at                             time.Time
	event, severity, title, device string
}

// openDigest is a channel's digest from its first alert until it is sent.
type openDigest struct {
	period time.Duration // the channel's digest_sec when the digest opened
	items  []digestItem  // at most maxDigestItems
	total  int           // every alert merged, listed or not
	maxSev string        // highest severity among them
}

// add merges one alert notification into the digest.
func (p *openDigest) add(msg Message) {
	p.total++
	if len(p.items) < maxDigestItems {
		p.items = append(p.items, digestItem{at: msg.At, event: msg.Event, severity: msg.Severity, title: msg.Title, device: msg.Device})
	}
	if severityRank(msg.Severity) > severityRank(p.maxSev) {
		p.maxSev = msg.Severity
	}
}

// buildDigest renders a digest in lang: one line per alert, oldest first, at
// most digestLines of them, the times in loc. With a public URL it links to
// the panel's alert list. The caller sets At.
func buildDigest(p *openDigest, lang string, loc *time.Location, publicURL string) Message {
	items := slices.Clone(p.items)
	slices.SortStableFunc(items, func(a, b digestItem) int { return a.at.Compare(b.at) })
	shown := min(len(items), digestLines)
	lines := make([]string, 0, shown+1)
	for _, it := range items[:shown] {
		lines = append(lines, digestLine(it, lang, loc))
	}
	if more := p.total - shown; more > 0 {
		lines = append(lines, moreText(more, lang))
	}
	sev := p.maxSev
	if !ValidSeverity(sev) {
		sev = "info"
	}
	m := Message{
		Event: EventDigest, Severity: sev, Lang: lang,
		Title: digestTitle(p.total, int(p.period/time.Minute), lang),
		Body:  strings.Join(lines, "\n"),
	}
	if publicURL != "" {
		m.URL = strings.TrimRight(publicURL, "/") + "/alerts"
	}
	return m
}

// digestTitle is "N alerts in the last M minutes" or its Chinese form.
func digestTitle(n, minutes int, lang string) string {
	if lang == langZH {
		return fmt.Sprintf("最近 %d 分钟内 %d 条告警", minutes, n)
	}
	noun := "alerts"
	if n == 1 {
		noun = "alert"
	}
	if minutes == 1 {
		return fmt.Sprintf("%d %s in the last minute", n, noun)
	}
	return fmt.Sprintf("%d %s in the last %d minutes", n, noun, minutes)
}

// digestTag is the subject tag of a digest.
func digestTag(lang string) string {
	if lang == langZH {
		return "摘要"
	}
	return "DIGEST"
}

// digestLine is "SEVERITY · title · device · firing|resolved · HH:MM"; the
// device is left out when the alert has none.
func digestLine(it digestItem, lang string, loc *time.Location) string {
	parts := []string{severityWord(it.severity, lang), oneLine(truncateBytes(it.title, maxDigestTitleBytes))}
	if it.device != "" {
		parts = append(parts, oneLine(it.device))
	}
	state := "firing"
	if lang == langZH {
		state = "触发"
	}
	if it.event == EventResolved {
		state = "resolved"
		if lang == langZH {
			state = "恢复"
		}
	}
	parts = append(parts, state, it.at.In(loc).Format("15:04"))
	return strings.Join(parts, " · ")
}

// moreText counts the alerts a digest or summary does not list.
func moreText(n int, lang string) string {
	if lang == langZH {
		return fmt.Sprintf("另有 %d 条", n)
	}
	return fmt.Sprintf("and %d more", n)
}

// severityWord names a severity; an unknown one counts as info.
func severityWord(sev, lang string) string {
	if !ValidSeverity(sev) {
		sev = "info"
	}
	if lang == langZH {
		return map[string]string{"info": "提示", "warning": "警告", "critical": "严重"}[sev]
	}
	return strings.ToUpper(sev)
}

// oneLine collapses all whitespace, line breaks included, to single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// rateSummary is the title and body of the message that replaces the alerts
// a channel could not send within its per-minute budget. titles are the
// first ones folded (at most digestLines); n counts all of them.
func rateSummary(n int, titles []string, lang string) (title, body string) {
	lines := make([]string, 0, len(titles)+3)
	if lang == langZH {
		title = fmt.Sprintf("另有 %d 条告警", n)
		lines = append(lines, fmt.Sprintf("该渠道每分钟最多发送 %d 条通知，以下 %d 条通知已合并到这条摘要：", ratePerMinute, n))
	} else {
		title = fmt.Sprintf("%d more alerts", n)
		lines = append(lines, fmt.Sprintf("This channel is limited to %d notifications per minute. %d notifications were merged into this summary:", ratePerMinute, n))
	}
	for _, t := range titles {
		lines = append(lines, "- "+oneLine(t))
	}
	if more := n - len(titles); more > 0 {
		lines = append(lines, moreText(more, lang))
	}
	if lang == langZH {
		lines = append(lines, "详情请打开面板。")
	} else {
		lines = append(lines, "Open the panel for details.")
	}
	return title, strings.Join(lines, "\n")
}
