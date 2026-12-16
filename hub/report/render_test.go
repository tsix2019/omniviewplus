package report

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

// goldenDoc is the report of the hand-worked example (see Task 9): week
// 2027-02-22 to 2027-02-28 in UTC, generated on Monday 2027-03-01 09:00 UTC.
// web-1's availability is 96.42: the status pages floor to two decimals.
func goldenDoc(locale string) *Doc {
	f := func(v float64) *float64 { return &v }
	return &Doc{
		Version: DocVersion, ReportID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: locale,
		ScopeType: "global", PeriodStart: 1803254400000, PeriodEnd: 1803859200000, PrevStart: 1802649600000,
		GeneratedAt: 1803891600000, DeviceCount: 3,
		Availability: []AvailabilityRow{{DeviceID: 1, DeviceName: "web-1", Percent: 96.42}, {DeviceID: 2, DeviceName: "db-1", Percent: 100}},
		Alerts: AlertSummary{Total: 5, Critical: 1, Warning: 3, Info: 1, TopDevices: []AlertDeviceRow{
			{DeviceID: 1, DeviceName: "web-1", Total: 3, Critical: 1, Warning: 2},
			{DeviceID: 2, DeviceName: "db-1", Total: 1, Info: 1},
		}},
		Resources: []ResourceRow{
			{DeviceID: 2, DeviceName: "db-1", Disk: Stat{Avg: f(88.48), Peak: f(89.96)}},
			{DeviceID: 1, DeviceName: "web-1",
				CPU:  Stat{Avg: f(25), Peak: f(50), AvgChange: f(5), PeakChange: f(20)},
				Mem:  Stat{Avg: f(33.37), Peak: f(36)},
				Disk: Stat{Avg: f(81), Peak: f(90), AvgChange: f(2), PeakChange: f(10)}},
		},
		DiskForecasts: []ForecastRow{{DeviceID: 2, DeviceName: "db-1", Mount: "/var", Days: 10}},
		Expiring: []ExpiryRow{
			{ProbeID: 12, Name: "example.com", Kind: "domain", DaysLeft: 3},
			{ProbeID: 13, Name: "edge cert", Kind: "tls", DeviceID: 3, DeviceName: "edge-1", DaysLeft: 5},
			{ProbeID: 10, Name: "db cert", Kind: "tls", DeviceID: 2, DeviceName: "db-1", DaysLeft: 12.3},
		},
		Traffic: []TrafficRow{{DeviceID: 2, DeviceName: "db-1", CycleStart: 1803859200000, UsedBytes: 429496729600,
			QuotaBytes: 1099511627776, Percent: f(39.06)}},
	}
}

const goldenURL = "https://ovp.example.com/settings/reports/7/history?period=1803254400000"

func TestRenderText(t *testing.T) {
	en, err := Render(goldenDoc("en"), goldenURL)
	if err != nil {
		t.Fatal(err)
	}
	if en.Title != "Weekly report: Weekly ops (2027-02-22 – 2027-02-28)" {
		t.Errorf("en title = %q", en.Title)
	}
	wantEN := "Devices: 3 · All devices\n" +
		"Lowest availability: web-1 96.42%\n" +
		"Alerts: 5 (critical 1, warning 3, info 1)\n" +
		"Disks predicted to be full within 14 days: 1\n" +
		"Certificates and domains expiring within 30 days: 3"
	if en.Text != wantEN {
		t.Errorf("en text =\n%s\nwant\n%s", en.Text, wantEN)
	}

	zh, err := Render(goldenDoc("zh-CN"), goldenURL)
	if err != nil {
		t.Fatal(err)
	}
	if zh.Title != "周报：Weekly ops（2027-02-22 – 2027-02-28）" {
		t.Errorf("zh-CN title = %q", zh.Title)
	}
	wantZH := "设备数：3 · 全部设备\n" +
		"最低可用率：web-1 96.42%\n" +
		"告警：5 次（严重 1，警告 3，提示 1）\n" +
		"预计 14 天内写满的磁盘：1 个\n" +
		"30 天内到期的证书与域名：3 个"
	if zh.Text != wantZH {
		t.Errorf("zh-CN text =\n%s\nwant\n%s", zh.Text, wantZH)
	}

	// Monthly wording, a group scope and an empty report.
	d := goldenDoc("en")
	d.Period, d.ScopeType, d.ScopeValue, d.ScopeName = "monthly", "group", "prod", "prod"
	d.Availability, d.DiskForecasts, d.Expiring = []AvailabilityRow{}, []ForecastRow{}, []ExpiryRow{}
	d.Alerts = AlertSummary{TopDevices: []AlertDeviceRow{}}
	r, err := Render(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.Title, "Monthly report: ") || !strings.Contains(r.Text, "Group prod") ||
		!strings.Contains(r.Text, "No device existed during this period.") || !strings.Contains(r.Text, "Alerts: 0 (critical 0, warning 0, info 0)") {
		t.Errorf("monthly empty report:\n%s\n%s", r.Title, r.Text)
	}
	if strings.Contains(r.HTML, "<a ") {
		t.Error("the panel link must be left out when there is no public URL")
	}
}

// TestRenderTextVariants covers the summary lines the golden report does not
// reach: every device fully available, a device scope, an unknown language.
func TestRenderTextVariants(t *testing.T) {
	d := goldenDoc("zh-CN")
	d.ScopeType, d.ScopeValue, d.ScopeName = "device", "2", "db-1"
	d.Availability = []AvailabilityRow{{DeviceID: 2, DeviceName: "db-1", Percent: 100}}
	r, err := Render(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "设备 db-1") || !strings.Contains(r.Text, "所有设备全程可用。") {
		t.Errorf("device scope, all up:\n%s", r.Text)
	}

	// The lowest availability is computed, not taken from the first row.
	d = goldenDoc("en")
	d.Availability = []AvailabilityRow{{DeviceID: 2, DeviceName: "db-1", Percent: 100}, {DeviceID: 3, DeviceName: "edge-1", Percent: 99.5},
		{DeviceID: 1, DeviceName: "web-1", Percent: 96.42}, {DeviceID: 4, DeviceName: "late-1", Percent: 96.42}}
	r, err = Render(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "Lowest availability: web-1 96.42%") {
		t.Errorf("unsorted availability:\n%s", r.Text)
	}

	// A traffic plan without a quota.
	d = goldenDoc("zh-CN")
	d.Traffic[0].QuotaBytes, d.Traffic[0].Percent = 0, nil
	r, err = Render(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.HTML, ">未设额度<") {
		t.Error("a plan without a quota must say so")
	}

	fr, err := Render(goldenDoc("fr"), "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fr.Title, "Weekly report: ") || !strings.Contains(fr.HTML, `<html lang="en">`) {
		t.Errorf("an unknown language must fall back to English: %q", fr.Title)
	}
}

// TestRenderTimeZone shows dates in the report's zone and refuses a zone
// that does not load.
func TestRenderTimeZone(t *testing.T) {
	d := goldenDoc("en")
	d.TZ = "Asia/Shanghai"
	// The same week in Shanghai: 2027-02-22 00:00 +08:00 is 8 hours earlier in UTC.
	d.PeriodStart, d.PeriodEnd = 1803254400000-8*hourMS, 1803859200000-8*hourMS
	r, err := Render(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Title, "(2027-02-22 – 2027-02-28)") || !strings.Contains(r.HTML, "2027-02-22 – 2027-02-28 (Asia/Shanghai)") ||
		!strings.Contains(r.HTML, "2027-03-01 17:00 CST") {
		t.Errorf("Shanghai report:\n%s\n%s", r.Title, r.HTML)
	}
	// An empty zone is UTC (tzname.Load), and the period line says so.
	d = goldenDoc("en")
	d.TZ = ""
	if r, err = Render(d, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.HTML, "()") || !strings.Contains(r.HTML, "2027-02-22 – 2027-02-28 (UTC)") {
		t.Errorf("empty zone:\n%s", r.HTML)
	}
	d.TZ = "Nowhere/Atlantis"
	if _, err := Render(d, ""); err == nil {
		t.Error("an unknown zone must be an error")
	}
}

// TestRenderCleansText keeps control and bidi characters out of the title and
// the plain-text summary, whichever path the document took (a stored
// document is rendered again for "send now" and the history).
func TestRenderCleansText(t *testing.T) {
	d := goldenDoc("en")
	d.Name = "ops\r\nBcc: x@example.com"
	d.ScopeType, d.ScopeName = "group", "pr\u202eod\x00"
	d.Availability[0].DeviceName = "web\n-1\x1b[31m\u2028"
	d.Expiring[0].Name = "exa\u2029mple"
	r, err := Render(d, "")
	if err != nil {
		t.Fatal(err)
	}
	bad := func(c rune) bool {
		return c != '\n' && unicode.IsControl(c) || c >= 0x202A && c <= 0x202E || c >= 0x2066 && c <= 0x2069 || c == 0x2028 || c == 0x2029
	}
	if strings.ContainsFunc(r.Title, func(c rune) bool { return c == '\n' || bad(c) }) {
		t.Errorf("title has a control character: %q", r.Title)
	}
	if strings.ContainsFunc(r.Text, bad) {
		t.Errorf("text has a control character: %q", r.Text)
	}
	if lines := strings.Split(r.Text, "\n"); len(lines) != 5 {
		t.Errorf("a name must not add lines to the summary: %q", r.Text)
	}
	if !strings.Contains(r.Text, "Lowest availability: web-1[31m 96.42%") || !strings.Contains(r.Text, "Group prod") {
		t.Errorf("text = %q", r.Text)
	}
	if strings.ContainsAny(r.HTML, "\u2028\u2029") {
		t.Error("the HTML has a line or paragraph separator")
	}
}

func TestRenderGolden(t *testing.T) {
	for _, locale := range []string{"en", "zh-CN"} {
		t.Run(locale, func(t *testing.T) {
			r, err := Render(goldenDoc(locale), goldenURL)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", "weekly_"+locale+".golden.html")
			if *update {
				if err := os.MkdirAll("testdata", 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(r.HTML), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run the test once with -update to create it)", err)
			}
			if r.HTML != string(want) {
				t.Errorf("HTML differs from %s; if the change is intended, rerun with -update and review the diff", path)
			}
		})
	}
}

// TestRenderEmailRules checks the email constraints of the spec: inline
// styles, no external resources, no images.
func TestRenderEmailRules(t *testing.T) {
	for _, locale := range Locales() {
		r, err := Render(goldenDoc(locale), goldenURL)
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(r.HTML)
		for _, banned := range []string{"<img", "<script", "<link", "<style", "<iframe", "<object", "<svg", "src=", "url(", "@import", "background-image"} {
			if strings.Contains(lower, banned) {
				t.Errorf("%s: the email contains %q", locale, banned)
			}
		}
		// The only link is the panel link.
		hrefs := regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(r.HTML, -1)
		if len(hrefs) != 1 || hrefs[0][1] != goldenURL {
			t.Errorf("%s: links = %v, want only the panel link", locale, hrefs)
		}
		// Every visible block element carries its own style.
		for _, tag := range regexp.MustCompile(`<(?:table|td|th|h1|h2|p|ul|li|a|body)\b[^>]*>`).FindAllString(r.HTML, -1) {
			if !strings.Contains(tag, ` style="`) {
				t.Errorf("%s: element without inline style: %s", locale, tag)
			}
		}
		if !strings.Contains(r.HTML, `<html lang="`+locale+`">`) {
			t.Errorf("%s: missing <html lang>", locale)
		}
		// Values are escaped.
		d := goldenDoc(locale)
		d.Availability[0].DeviceName = `<b>"x"</b>`
		esc, err := Render(d, goldenURL)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(esc.HTML, `<b>"x"</b>`) || !strings.Contains(esc.HTML, "&lt;b&gt;&#34;x&#34;&lt;/b&gt;") {
			t.Errorf("%s: a device name was not escaped", locale)
		}
	}
}

// TestRenderEscapesEveryValue puts markup into every text that comes from
// users or agents (report, scope, device, mount and probe names) and checks
// that none of it reaches the HTML unescaped, and that a script URL never
// becomes a link.
func TestRenderEscapesEveryValue(t *testing.T) {
	const evil = `<i x="1">'&`
	d := goldenDoc("en")
	d.Name, d.ScopeType, d.ScopeName = evil+"report", "group", evil+"group"
	d.Availability[0].DeviceName = evil + "avail"
	d.Alerts.TopDevices[0].DeviceName = evil + "alerts"
	d.Resources[0].DeviceName = evil + "res"
	d.DiskForecasts[0].DeviceName, d.DiskForecasts[0].Mount = evil+"fc", evil+"mount"
	d.Expiring[1].Name, d.Expiring[1].DeviceName = evil+"probe", evil+"probedev"
	d.Traffic[0].DeviceName = evil + "traffic"
	r, err := Render(d, `javascript:alert(1)`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.HTML, "<i ") || strings.Contains(r.HTML, `"1"`) || strings.Contains(r.HTML, "javascript:") {
		t.Errorf("unescaped value in:\n%s", r.HTML)
	}
	for _, suffix := range []string{"report", "group", "avail", "alerts", "res", "fc", "mount", "probe", "probedev", "traffic"} {
		if !strings.Contains(r.HTML, "&lt;i x=&#34;1&#34;&gt;&#39;&amp;"+suffix) {
			t.Errorf("%s: escaped value missing", suffix)
		}
	}
	// Only an absolute http(s) URL with a host becomes the link.
	for _, c := range []struct {
		url  string
		link bool
	}{
		{"mailto:ops@example.com", false},
		{"//evil.example/x", false},
		{"/x", false},
		{"https://", false},
		{"ftp://ovp.example.com/x", false},
		{"%zz", false},
		{"HTTP://ok", true},
		{"http://ovp.example.com:8080/settings/reports/7/history?period=1&x=2", true},
	} {
		rr, err := Render(goldenDoc("en"), c.url)
		if err != nil {
			t.Fatal(err)
		}
		hrefs := regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(rr.HTML, -1)
		if !c.link && (len(hrefs) != 0 || strings.Contains(rr.HTML, "<a ")) {
			t.Errorf("%q must not become a link: %v", c.url, hrefs)
		}
		if c.link && len(hrefs) != 1 {
			t.Errorf("%q must become the panel link: %v", c.url, hrefs)
		}
	}

	// The text parts are plain text, not HTML: they keep the characters.
	if !strings.Contains(r.Title, evil+"report") {
		t.Errorf("title = %q", r.Title)
	}
}
