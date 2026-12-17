package report

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A scheduled report hands its language to the channels, so the time line of
// a zh-CN report's plain text is Chinese too (phase 6 item 12).
func TestScheduledReportMessageIsInTheReportLanguage(t *testing.T) {
	e := newSchedEnv(t) // a zh-CN report
	e.clk.Advance(time.Minute)
	e.svc.Tick(context.Background())
	m := e.out.one(t).msg
	if m.Lang != "zh-CN" {
		t.Fatalf("message lang = %q, want zh-CN", m.Lang)
	}
	if text := m.Text(); !strings.Contains(text, "\n时间：") || strings.Contains(text, "Time:") {
		t.Fatalf("the zh-CN report text has no Chinese time line:\n%s", text)
	}
}
