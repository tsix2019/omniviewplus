package notify

import (
	"bytes"
	"net/mail"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A zh-CN report's time line is Chinese (phase 6 item 12); other messages,
// digests included, keep the English line.
func TestTimeLineFollowsTheReportLanguage(t *testing.T) {
	at := time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)
	zh := Message{Event: EventReport, Severity: "info", Title: "周报", Body: "设备数：3", Lang: "zh-CN", At: at}
	if got, want := zh.Details(), "设备数：3\n时间：2027-03-01 09:00:00 UTC"; got != want {
		t.Errorf("zh-CN details = %q, want %q", got, want)
	}
	if got := vendorLines(zh, true, false); got[len(got)-1] != "时间：2027-03-01T09:00:00Z" {
		t.Errorf("zh-CN vendor lines = %q", got)
	}
	en := zh
	en.Lang = "en"
	if got, want := en.Details(), "设备数：3\nTime: 2027-03-01 09:00:00 UTC"; got != want {
		t.Errorf("en details = %q, want %q", got, want)
	}
	if got := vendorLines(en, true, false); got[len(got)-1] != "Time: 2027-03-01T09:00:00Z" {
		t.Errorf("en vendor lines = %q", got)
	}
	dg := zh
	dg.Event = EventDigest
	if got := dg.Details(); !strings.HasSuffix(got, "\nTime: 2027-03-01 09:00:00 UTC") {
		t.Errorf("digest details = %q, want the English time line", got)
	}
	if got := sampleMsg.Details(); !strings.HasSuffix(got, "\nTime: 2027-01-15 08:00:00 UTC") {
		t.Errorf("alert details = %q, want the English time line", got)
	}
}

// Every email carries a new Message-ID at the sender's domain.
func TestEmailCarriesAMessageID(t *testing.T) {
	re := regexp.MustCompile(`^<[0-9a-f]{32}@example\.com>$`)
	seen := map[string]bool{}
	for _, msg := range []Message{sampleMsg, reportMessage()} {
		for i := 0; i < 2; i++ {
			raw := buildEmail(emailConfig{From: "OmniViewPlus <ovp@example.com>", To: []string{"a@example.com"}}, msg)
			m, err := mail.ReadMessage(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			id := m.Header.Get("Message-ID")
			if !re.MatchString(id) {
				t.Fatalf("Message-ID = %q", id)
			}
			if seen[id] {
				t.Fatalf("Message-ID %s was used twice", id)
			}
			seen[id] = true
		}
	}
}

func TestMessageIDDomain(t *testing.T) {
	for from, want := range map[string]string{
		"ovp@example.com":               "example.com",
		"Ops <alerts@mail.example.org>": "mail.example.org",
		"not an address":                "omniviewplus.invalid",
		"":                              "omniviewplus.invalid",
	} {
		if got := messageIDDomain(from); got != want {
			t.Errorf("messageIDDomain(%q) = %q, want %q", from, got, want)
		}
	}
}
