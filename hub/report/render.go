package report

import (
	"bytes"
	"fmt"
	"html/template"
	"math"
	"net/url"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/tzname"
)

// Rendered is a report ready to be sent.
type Rendered struct {
	Title string // the email subject and the first line of chat messages
	Text  string // plain-text summary for chat channels and the text part of emails
	HTML  string // the email body: inline styles only, no external resources, no images
}

// lowAvailability is the percentage below which availability is shown in red.
const lowAvailability = 99.0

// lineSeparators are U+2028 and U+2029. display.Clean keeps them (they are
// not control characters), but chat clients and mail headers may break a
// line at them.
var lineSeparators = strings.NewReplacer("\u2028", "", "\u2029", "")

// shown is a name as the report shows it: cleaned of control and bidi
// characters (see clean) and of the line and paragraph separators.
func shown(s string) string { return lineSeparators.Replace(clean(s)) }

// panelLink returns u if it is an absolute http or https URL with a host,
// and "" otherwise, which leaves the link out of the email. html/template
// would only drop javascript: and similar schemes; mailto:, relative and
// scheme-relative URLs would get through.
func panelLink(u string) string {
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	return u
}

type availView struct {
	Name, Pct string
	Low       bool
}

type alertView struct {
	Name                           string
	Total, Critical, Warning, Info int
}

type resView struct {
	Name                          string
	CPUAvg, CPUPeak, CPUChange    string
	MemAvg, MemPeak, MemChange    string
	DiskAvg, DiskPeak, DiskChange string
}

type forecastView struct{ Name, Mount, Days string }

type expiryView struct{ Name, Kind, Device, Days string }

type trafficView struct{ Name, Cycle, Used, Quota, Share string }

type page struct {
	T              *texts
	Title          string
	PeriodLine     string
	ScopeLine      string
	Summary        []string
	URL            string
	Availability   []availView
	Alerts         AlertSummary
	TopDevices     []alertView
	Resources      []resView
	Forecasts      []forecastView
	ForecastsTitle string
	Expiring       []expiryView
	ExpiringTitle  string
	Traffic        []trafficView
	Footer         string
}

// Render renders doc in doc.Locale (English when the language is unknown),
// with dates and times in doc.TZ. panelURL links to the report in the panel;
// a panelURL that is empty or not an absolute http(s) URL leaves the link
// out. Every name is cleaned of control, bidi and line separator characters
// again, so that a stored document cannot put them into a subject line or a
// chat message; html/template escapes them in the HTML.
func Render(doc *Doc, panelURL string) (Rendered, error) {
	t := textsFor(doc.Locale)
	loc, err := tzname.Load(doc.TZ)
	if err != nil {
		return Rendered{}, err
	}
	p := page{T: t, URL: panelLink(panelURL),
		ForecastsTitle: fmt.Sprintf(t.Forecasts, fmtLimit(attention.ForecastHorizon)),
		ExpiringTitle:  fmt.Sprintf(t.Expiring, fmtLimit(attention.ExpiryDays))}

	kind := t.Weekly
	if doc.Period == "monthly" {
		kind = t.Monthly
	}
	dates := fmtRange(doc.PeriodStart, doc.PeriodEnd, loc)
	p.Title = fmt.Sprintf(t.TitleFmt, kind, shown(doc.Name), dates)
	zone := doc.TZ
	if zone == "" { // tzname.Load("") is UTC
		zone = "UTC"
	}
	p.PeriodLine = fmt.Sprintf(t.PeriodFmt, dates, zone)
	p.ScopeLine = scopeLine(doc, t)
	p.Footer = fmt.Sprintf(t.FooterFmt, fmtDateTime(doc.GeneratedAt, loc))
	p.Summary = summary(doc, t)
	p.Alerts = doc.Alerts

	for _, a := range doc.Availability {
		p.Availability = append(p.Availability, availView{Name: shown(a.DeviceName), Pct: fmtPct(a.Percent, 2), Low: a.Percent < lowAvailability})
	}
	for _, a := range doc.Alerts.TopDevices {
		p.TopDevices = append(p.TopDevices, alertView{Name: shown(a.DeviceName), Total: a.Total, Critical: a.Critical, Warning: a.Warning, Info: a.Info})
	}
	for _, r := range doc.Resources {
		p.Resources = append(p.Resources, resView{
			Name:   shown(r.DeviceName),
			CPUAvg: fmtOptPct(r.CPU.Avg), CPUPeak: fmtOptPct(r.CPU.Peak), CPUChange: fmtChange(r.CPU.AvgChange),
			MemAvg: fmtOptPct(r.Mem.Avg), MemPeak: fmtOptPct(r.Mem.Peak), MemChange: fmtChange(r.Mem.AvgChange),
			DiskAvg: fmtOptPct(r.Disk.Avg), DiskPeak: fmtOptPct(r.Disk.Peak), DiskChange: fmtChange(r.Disk.AvgChange),
		})
	}
	for _, f := range doc.DiskForecasts {
		p.Forecasts = append(p.Forecasts, forecastView{Name: shown(f.DeviceName), Mount: shown(f.Mount), Days: fmtDays(f.Days, t)})
	}
	for _, e := range doc.Expiring {
		v := expiryView{Name: shown(e.Name), Kind: t.KindTLS, Device: shown(e.DeviceName), Days: fmtDays(e.DaysLeft, t)}
		if e.Kind == "domain" {
			v.Kind = t.KindDomain
		}
		if e.DeviceID == 0 {
			v.Device = t.Hub
		}
		p.Expiring = append(p.Expiring, v)
	}
	for _, tr := range doc.Traffic {
		v := trafficView{Name: shown(tr.DeviceName), Cycle: fmtDate(tr.CycleStart, loc), Used: fmtBytes(tr.UsedBytes), Quota: t.NoQuota, Share: dash}
		if tr.QuotaBytes > 0 {
			v.Quota = fmtBytes(tr.QuotaBytes)
		}
		if tr.Percent != nil {
			v.Share = fmtPct(*tr.Percent, 1)
		}
		p.Traffic = append(p.Traffic, v)
	}

	var b bytes.Buffer
	if err := emailTemplate.Execute(&b, p); err != nil {
		return Rendered{}, err
	}
	return Rendered{Title: p.Title, Text: strings.Join(p.Summary, "\n"), HTML: b.String()}, nil
}

func scopeLine(doc *Doc, t *texts) string {
	switch doc.ScopeType {
	case "group":
		return fmt.Sprintf(t.ScopeGroupFmt, shown(doc.ScopeName))
	case "device":
		return fmt.Sprintf(t.ScopeDevFmt, shown(doc.ScopeName))
	}
	return t.ScopeGlobal
}

// summary is the short version used by chat channels, one fact per line.
func summary(doc *Doc, t *texts) []string {
	lines := []string{fmt.Sprintf(t.DevicesFmt, doc.DeviceCount) + " · " + scopeLine(doc, t)}
	low := lowest(doc.Availability)
	switch {
	case len(doc.Availability) == 0:
		lines = append(lines, t.AvailabilityNone)
	case low != nil && low.Percent < 100:
		lines = append(lines, fmt.Sprintf(t.LowestFmt, shown(low.DeviceName), fmtPct(low.Percent, 2)))
	default:
		lines = append(lines, t.AllUp)
	}
	a := doc.Alerts
	lines = append(lines,
		fmt.Sprintf(t.AlertsFmt, a.Total, a.Critical, a.Warning, a.Info),
		fmt.Sprintf(t.ForecastsFmt, fmtLimit(attention.ForecastHorizon), len(doc.DiskForecasts)),
		fmt.Sprintf(t.ExpiringFmt, fmtLimit(attention.ExpiryDays), len(doc.Expiring)))
	return lines
}

// lowest returns the row with the lowest availability, the first one on a
// tie, or nil when no row has a number. Build sorts the rows lowest first,
// but a document from elsewhere need not be sorted.
func lowest(rows []AvailabilityRow) *AvailabilityRow {
	var low *AvailabilityRow
	for i := range rows {
		if math.IsNaN(rows[i].Percent) {
			continue
		}
		if low == nil || rows[i].Percent < low.Percent {
			low = &rows[i]
		}
	}
	return low
}

// The email layout. Every element carries its own style attribute because
// many mail clients drop <style> blocks; there are no images, scripts,
// stylesheets or other external resources.
var emailTemplate = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="{{.T.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
</head>
<body style="margin:0;padding:0;background-color:#f3f4f6;color:#111827;font-family:-apple-system,'Segoe UI',Roboto,Arial,'PingFang SC','Microsoft YaHei',sans-serif;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background-color:#f3f4f6;border-collapse:collapse;">
<tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="640" cellpadding="0" cellspacing="0" style="width:100%;max-width:640px;background-color:#ffffff;border:1px solid #e5e7eb;border-collapse:separate;border-radius:8px;">
<tr><td style="padding:24px;">
<h1 style="margin:0 0 4px 0;font-size:20px;line-height:28px;color:#111827;">{{.Title}}</h1>
<p style="margin:0 0 16px 0;font-size:13px;line-height:20px;color:#6b7280;">{{.PeriodLine}} · {{.ScopeLine}}</p>
<ul style="margin:0 0 16px 0;padding:0 0 0 20px;font-size:14px;line-height:22px;">
{{- range .Summary}}
<li style="margin:0;">{{.}}</li>
{{- end}}
</ul>
{{- if .URL}}
<p style="margin:0 0 8px 0;font-size:14px;line-height:22px;"><a href="{{.URL}}" style="color:#2563eb;text-decoration:underline;">{{.T.OpenPanel}}</a></p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Availability}}</h2>
{{- if .Availability}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Availability}}</th></tr>
{{- range .Availability}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td>{{if .Low}}<td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b91c1c;font-weight:600;">{{.Pct}}</td>{{else}}<td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Pct}}</td>{{end}}</tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.AvailabilityNone}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Alerts}}</h2>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Total}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Critical}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Warning}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Info}}</th></tr>
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;font-weight:600;">{{.Alerts.Total}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b91c1c;">{{.Alerts.Critical}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b45309;">{{.Alerts.Warning}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#1d4ed8;">{{.Alerts.Info}}</td></tr>
</table>
{{- if .TopDevices}}
<p style="margin:12px 0 4px 0;font-size:13px;line-height:20px;font-weight:600;">{{.T.TopDevices}}</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Total}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Critical}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Warning}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Info}}</th></tr>
{{- range .TopDevices}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Total}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Critical}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Warning}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Info}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:12px 0 0 0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.NoAlerts}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Resources}}</h2>
{{- if .Resources}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:12px;line-height:18px;">
<tr><th style="text-align:left;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th colspan="3" style="text-align:center;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.CPU}}</th><th colspan="3" style="text-align:center;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Mem}}</th><th colspan="3" style="text-align:center;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Disk}}</th></tr>
<tr><th style="padding:0 4px 6px 4px;border-bottom:1px solid #e5e7eb;"></th>
{{- range $i := .ResourceColumns}}<th style="text-align:right;padding:0 4px 6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:400;">{{$i}}</th>{{end}}</tr>
{{- range .Resources}}
<tr><td style="text-align:left;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.CPUAvg}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.CPUPeak}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;color:#6b7280;">{{.CPUChange}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.MemAvg}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.MemPeak}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;color:#6b7280;">{{.MemChange}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.DiskAvg}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.DiskPeak}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;color:#6b7280;">{{.DiskChange}}</td></tr>
{{- end}}
</table>
<p style="margin:8px 0 0 0;font-size:12px;line-height:18px;color:#6b7280;">{{.T.ResourcesNote}}</p>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.ForecastsTitle}}</h2>
{{- if .Forecasts}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Mount}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.DaysLeft}}</th></tr>
{{- range .Forecasts}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Mount}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b91c1c;font-weight:600;">{{.Days}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.ExpiringTitle}}</h2>
{{- if .Expiring}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Name}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Kind}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.DaysLeft}}</th></tr>
{{- range .Expiring}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Kind}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Device}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Days}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Traffic}}</h2>
{{- if .Traffic}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.CycleStart}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Used}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Quota}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Share}}</th></tr>
{{- range .Traffic}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Cycle}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Used}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Quota}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Share}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}
</td></tr>
</table>
<p style="margin:12px 0 0 0;font-size:12px;line-height:18px;color:#6b7280;">{{.Footer}}</p>
</td></tr>
</table>
</body>
</html>
`))

// ResourceColumns are the sub-headings under CPU, memory and disk.
func (p page) ResourceColumns() []string {
	t := p.T
	return []string{t.Avg, t.Peak, t.Change, t.Avg, t.Peak, t.Change, t.Avg, t.Peak, t.Change}
}
