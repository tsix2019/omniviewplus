package notify

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

var digestT0 = time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)

func TestValidDigestSec(t *testing.T) {
	for _, s := range []int{0, 60, 300, 900, 1800} {
		if !ValidDigestSec(s) {
			t.Errorf("ValidDigestSec(%d) = false", s)
		}
	}
	for _, s := range []int{-60, 1, 30, 59, 120, 600, 3600} {
		if ValidDigestSec(s) {
			t.Errorf("ValidDigestSec(%d) = true", s)
		}
	}
}

func TestLangOf(t *testing.T) {
	for in, want := range map[string]string{"": "en", "en": "en", "zh-TW": "en", "ja": "en", "zh-CN": "zh-CN"} {
		if got := langOf(in); got != want {
			t.Errorf("langOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDigestTitle(t *testing.T) {
	for _, c := range []struct {
		n, minutes int
		lang, want string
	}{
		{10, 5, "en", "10 alerts in the last 5 minutes"},
		{1, 5, "en", "1 alert in the last 5 minutes"},
		{3, 1, "en", "3 alerts in the last minute"},
		{1, 1, "en", "1 alert in the last minute"},
		{10, 5, "zh-CN", "最近 5 分钟内 10 条告警"},
		{1, 1, "zh-CN", "最近 1 分钟内 1 条告警"},
	} {
		if got := digestTitle(c.n, c.minutes, c.lang); got != c.want {
			t.Errorf("digestTitle(%d, %d, %s) = %q, want %q", c.n, c.minutes, c.lang, got, c.want)
		}
	}
}

func TestDigestSubjectTag(t *testing.T) {
	en := Message{Event: EventDigest, Severity: "warning", Title: "2 alerts in the last 5 minutes", Lang: "en"}
	zh := Message{Event: EventDigest, Severity: "warning", Title: "最近 5 分钟内 2 条告警", Lang: "zh-CN"}
	if got := en.Subject(); got != "[DIGEST] 2 alerts in the last 5 minutes" {
		t.Errorf("en Subject = %q", got)
	}
	if got := zh.Subject(); got != "[摘要] 最近 5 分钟内 2 条告警" {
		t.Errorf("zh Subject = %q", got)
	}
	if got := vendorTitle(en); got != "[DIGEST] 2 alerts in the last 5 minutes" {
		t.Errorf("en vendorTitle = %q", got)
	}
	if got := vendorTitle(zh); got != "[摘要] 最近 5 分钟内 2 条告警" {
		t.Errorf("zh vendorTitle = %q", got)
	}
	// Without Lang a digest is English.
	if got := (Message{Event: EventDigest, Title: "x"}).Subject(); got != "[DIGEST] x" {
		t.Errorf("Subject without Lang = %q", got)
	}
}

func TestBuildDigest(t *testing.T) {
	p := &openDigest{period: 15 * time.Minute}
	p.add(Message{Event: EventResolved, Severity: "warning", Title: "Disk almost full: nas (/data)", Device: "nas", At: digestT0.Add(7 * time.Minute)})
	p.add(Message{Event: EventRepeat, Severity: "info", Title: "Probe failed:\n api", At: digestT0.Add(2 * time.Minute)})
	p.add(Message{Event: EventEscalated, Severity: "warning", Title: "WAN down: gw", Device: "gw", At: digestT0.Add(2 * time.Minute)})
	p.add(Message{Event: EventFired, Severity: "", Title: "Odd", Device: "x", At: digestT0})

	m := buildDigest(p, "en", time.UTC, "https://mon.example.com/")
	want := strings.Join([]string{
		"INFO · Odd · x · firing · 08:00",
		"INFO · Probe failed: api · firing · 08:02",
		"WARNING · WAN down: gw · gw · firing · 08:02",
		"WARNING · Disk almost full: nas (/data) · nas · resolved · 08:07",
	}, "\n")
	if m.Body != want {
		t.Fatalf("body:\n%s\nwant:\n%s", m.Body, want)
	}
	if m.Event != EventDigest || m.Severity != "warning" || m.Title != "4 alerts in the last 15 minutes" ||
		m.URL != "https://mon.example.com/alerts" || m.Lang != "en" || m.AlertID != 0 || m.Device != "" || !m.At.IsZero() {
		t.Fatalf("unexpected digest: %+v", m)
	}

	zh := buildDigest(p, "zh-CN", time.FixedZone("CST", 8*3600), "")
	lines := strings.Split(zh.Body, "\n")
	if zh.Title != "最近 15 分钟内 4 条告警" || zh.URL != "" || zh.Lang != "zh-CN" || len(lines) != 4 ||
		lines[0] != "提示 · Odd · x · 触发 · 16:00" || lines[3] != "警告 · Disk almost full: nas (/data) · nas · 恢复 · 16:07" {
		t.Fatalf("unexpected zh digest: %+v", zh)
	}
}

func TestBuildDigestListsTwenty(t *testing.T) {
	p := &openDigest{period: 5 * time.Minute}
	for i := 25; i >= 1; i-- {
		p.add(Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("a%02d", i), At: digestT0.Add(time.Duration(i) * time.Second)})
	}
	lines := strings.Split(buildDigest(p, "en", time.UTC, "").Body, "\n")
	if len(lines) != 21 || lines[0] != "WARNING · a01 · firing · 08:00" || lines[19] != "WARNING · a20 · firing · 08:00" || lines[20] != "and 5 more" {
		t.Fatalf("lines: %q", lines)
	}

	// Past maxDigestItems only the count grows.
	big := &openDigest{period: time.Minute}
	for i := 0; i < maxDigestItems+5; i++ {
		big.add(Message{Event: EventFired, Severity: "info", Title: "x", At: digestT0})
	}
	if len(big.items) != maxDigestItems || big.total != maxDigestItems+5 {
		t.Fatalf("items %d, total %d", len(big.items), big.total)
	}
	m := buildDigest(big, "zh-CN", time.UTC, "")
	if m.Title != "最近 1 分钟内 1005 条告警" || !strings.HasSuffix(m.Body, "\n另有 985 条") || m.Severity != "info" {
		t.Fatalf("big digest: title %q, severity %q, body ends %q", m.Title, m.Severity, m.Body[len(m.Body)-20:])
	}
}

func TestRateSummary(t *testing.T) {
	title, body := rateSummary(3, []string{"a", "b\nc", "d"}, "en")
	if title != "3 more alerts" || body != "This channel is limited to 20 notifications per minute. 3 notifications were merged into this summary:\n- a\n- b c\n- d\nOpen the panel for details." {
		t.Fatalf("en: %q / %q", title, body)
	}
	var titles []string
	for i := 1; i <= 20; i++ {
		titles = append(titles, fmt.Sprintf("t%02d", i))
	}
	title, body = rateSummary(25, titles, "zh-CN")
	lines := strings.Split(body, "\n")
	if title != "另有 25 条告警" || len(lines) != 23 || lines[0] != "该渠道每分钟最多发送 20 条通知，以下 25 条通知已合并到这条摘要：" ||
		lines[1] != "- t01" || lines[20] != "- t20" || lines[21] != "另有 5 条" || lines[22] != "详情请打开面板。" {
		t.Fatalf("zh: %q / %q", title, lines)
	}
}

// A digest is one push: generic text in each user's language, or the full
// subject and body for phones that asked for it.
func TestAppPushOfDigest(t *testing.T) {
	msg := Message{Event: EventDigest, Severity: "warning", Title: "2 alerts in the last 5 minutes", Lang: "en",
		Body: "WARNING · a · nas · firing · 08:00\nWARNING · b · nas · firing · 08:01"}
	g := buildPush(store.PushTarget{Provider: "fcm", Token: "t", UserLocale: "zh-CN", MinSeverity: "info", Privacy: "generic"}, msg, "hub1")
	if _, ok := g.Data["alert_id"]; ok || g.Title != "OmniViewPlus" || g.Body != "有新的告警" || g.Data["event"] != "digest" || g.CollapseKey != "" {
		t.Fatalf("generic push: %+v", g)
	}
	f := buildPush(store.PushTarget{Provider: "fcm", Token: "t", MinSeverity: "info", Privacy: "full"}, msg, "hub1")
	if f.Title != "[DIGEST] 2 alerts in the last 5 minutes" || f.Body != "WARNING · a · nas · firing · 08:00 WARNING · b · nas · firing · 08:01" || f.Severity != "warning" {
		t.Fatalf("full push: %+v", f)
	}
}
