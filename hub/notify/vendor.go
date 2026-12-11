package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Helpers shared by the phase-2 vendor channels (discord, slack, gotify,
// serverchan, pushplus).

// vendorPost sends a POST through the phase-1 postBytes, so it shares its
// hardening: redirects are never followed (a 307 would replay a token header
// or body to another host), there is a 30 s backstop timeout, and transport
// errors never contain the request URL, because webhook URLs and send keys
// are secrets. It returns the status and up to 64 KiB of the response body.
func vendorPost(ctx context.Context, endpoint, contentType string, headers map[string]string, body []byte) (int, []byte, error) {
	h := http.Header{}
	h.Set("Content-Type", contentType)
	for k, v := range headers {
		h.Set(k, v)
	}
	return postBytes(ctx, endpoint, h, body)
}

// vendorConfig decodes a channel config strictly (decodeConfig): unknown,
// duplicate and case-variant keys are refused, so a key such as "SENDKEY"
// cannot decode into a secret field while slipping past the exact-key masking.
func vendorConfig(raw json.RawMessage, v any) error { return decodeConfig(raw, v) }

// vendorCheckURL accepts only http(s) URLs with a host name.
func vendorCheckURL(field, raw string) error { return validateHTTPURL(field, raw) }

// vendorCheckWebhook is vendorCheckURL for webhooks whose last path segment is
// the token. maskURL hides that segment, so the path must not be empty or end
// in "/", and the last segment must not be "slack" or "github": Discord's
// Slack- and GitHub-compatible webhooks (.../{id}/{token}/slack, see
// https://docs.discord.com/developers/resources/webhook) put the token one
// segment earlier. Any of these would be shown to users in clear.
func vendorCheckWebhook(field, raw string) error {
	if err := vendorCheckURL(field, raw); err != nil {
		return err
	}
	u, _ := url.Parse(raw) // parsed by vendorCheckURL
	p := u.EscapedPath()
	last := p[strings.LastIndexByte(p, '/')+1:]
	if last == "" || strings.EqualFold(last, "slack") || strings.EqualFold(last, "github") {
		return fmt.Errorf("%s must be the plain webhook URL, ending in its token (not in \"/\", /slack or /github)", field)
	}
	return nil
}

// vendorEventTag is the short label put in front of a title.
func vendorEventTag(event string) string {
	switch event {
	case EventFired:
		return "FIRING"
	case EventResolved:
		return "RESOLVED"
	case EventRepeat:
		return "STILL FIRING"
	case EventEscalated:
		return "ESCALATED"
	case EventTest:
		return "TEST"
	case EventSecurity:
		return "SECURITY"
	default:
		return strings.ToUpper(event)
	}
}

// vendorClean removes control characters, invalid UTF-8 and bidi controls
// (D2). Alert text is already cleaned where it is produced; this is defence
// in depth for the channels that render markup.
func vendorClean(s string) string {
	return display.StripBidi(validate.CleanString(s, len(s)))
}

// vendorTitle returns "[FIRING] <title>" on one cleaned line.
func vendorTitle(msg Message) string {
	title := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(msg.Title)
	return "[" + vendorEventTag(msg.Event) + "] " + vendorClean(title)
}

// vendorLines returns the message as cleaned plain-text lines: the body lines,
// then Device, Severity, optionally Time (UTC, RFC 3339) and the panel URL.
// Empty fields are skipped.
func vendorLines(msg Message, withTime, withURL bool) []string {
	var lines []string
	if msg.Body != "" {
		for _, l := range strings.Split(msg.Body, "\n") {
			lines = append(lines, vendorClean(l))
		}
	}
	if msg.Device != "" {
		lines = append(lines, "Device: "+vendorClean(msg.Device))
	}
	if msg.Severity != "" {
		lines = append(lines, "Severity: "+vendorClean(msg.Severity))
	}
	if withTime && !msg.At.IsZero() {
		lines = append(lines, "Time: "+msg.At.UTC().Format(time.RFC3339))
	}
	if withURL && msg.URL != "" {
		lines = append(lines, msg.URL)
	}
	return lines
}

// vendorTrunc shortens s to at most maxRunes runes, ending in "…" when cut.
func vendorTrunc(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	if maxRunes < 1 {
		return ""
	}
	r := []rune(s)
	return string(r[:maxRunes-1]) + "…"
}

// vendorMarkdownEscaper backslash-escapes the Markdown special characters
// (D17), so alert text cannot add links, images, headings, mentions or
// formatting in the channels that render Markdown (Discord, Server酱).
var vendorMarkdownEscaper = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`,
	"[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`,
)

func vendorMarkdown(s string) string { return vendorMarkdownEscaper.Replace(s) }

// vendorErrMsg makes a vendor-supplied error message safe to return: one
// cleaned line, at most 200 bytes, with the secret parts of endpoint (the
// whole URL, its path, query, query values, fragment and userinfo) and the
// given secrets replaced by "***". Callers pass a webhook token (the last path
// segment) explicitly, so a fixed segment such as Gotify's "message" stays
// readable. It is only used for a field parsed out of a response, never for a
// raw response body (A11-4).
func vendorErrMsg(s, endpoint string, secrets ...string) string {
	// Clean first, so a secret split by a control character is reassembled
	// before the scrub.
	s = vendorClean(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s))
	olds := append([]string(nil), secrets...)
	if endpoint != "" {
		olds = append(olds, endpoint)
		if u, err := url.Parse(endpoint); err == nil {
			olds = append(olds, u.RawQuery, u.Fragment)
			for _, p := range []string{u.EscapedPath(), u.Path} {
				if len(p) > 1 {
					olds = append(olds, p)
				}
			}
			for _, vs := range u.Query() {
				olds = append(olds, vs...)
			}
			if u.User != nil {
				olds = append(olds, u.User.String())
			}
		}
	}
	// One replacer, longest first: at any position the longest secret wins,
	// so a shorter part that is a prefix of a secret cannot leave the rest of
	// it behind.
	sort.SliceStable(olds, func(i, j int) bool { return len(olds[i]) > len(olds[j]) })
	var pairs []string
	for _, o := range olds {
		if o != "" {
			pairs = append(pairs, o, "***")
		}
	}
	if len(pairs) > 0 {
		s = strings.NewReplacer(pairs...).Replace(s)
	}
	return truncateBytes(s, 200)
}

// errVendorStatus is the error for a non-success HTTP status whose body has
// no usable message.
func errVendorStatus(name string, status int) error {
	return fmt.Errorf("%s: http %d", name, status)
}

// vendorWebhookToken is the last path segment of a webhook URL: the token of a
// Discord or Slack webhook, which error text must never repeat.
func vendorWebhookToken(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Path[strings.LastIndexByte(u.Path, '/')+1:]
}
