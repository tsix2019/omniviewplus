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
// in "/", and the last segment must not be a dot segment ("." or "..") or
// "slack" or "github": Discord's Slack- and GitHub-compatible webhooks
// (.../{id}/{token}/slack, see
// https://docs.discord.com/developers/resources/webhook) put the token one
// segment earlier. In each case the token would be shown to users in clear.
func vendorCheckWebhook(field, raw string) error {
	if err := vendorCheckURL(field, raw); err != nil {
		return err
	}
	u, _ := url.Parse(raw) // parsed by vendorCheckURL
	// Check the segment as written and decoded: the vendor routes on the
	// decoded path, so "sl%61ck" is the Slack form, "tok%2F" ends in "/" and
	// "%2e%2e" is a dot segment, which resolves away and leaves the token
	// before it unmasked.
	for _, last := range []string{lastSegment(u.EscapedPath()), lastSegment(u.Path)} {
		if last == "" || last == "." || last == ".." ||
			strings.EqualFold(last, "slack") || strings.EqualFold(last, "github") {
			return fmt.Errorf("%s must be the plain webhook URL, ending in its token (not in \"/\", \".\", \"..\", /slack or /github)", field)
		}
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
	case EventReport:
		return "" // a report's title already says what it is
	default:
		return strings.ToUpper(event)
	}
}

// vendorClean removes control characters, invalid UTF-8 and bidi controls
// (D2). Alert text is already cleaned where it is produced; this is defence
// in depth for the channels that render markup.
func vendorClean(s string) string {
	return display.Clean(s, len(s)) // len(s) bytes >= runes: never truncates
}

// vendorTitle returns "[FIRING] <title>" on one cleaned line, or just the
// title for an event without a tag (reports).
func vendorTitle(msg Message) string {
	title := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(msg.Title)
	tag := vendorEventTag(msg.Event)
	if msg.Event == EventDigest {
		tag = digestTag(msg.Lang)
	}
	if tag == "" {
		return vendorClean(title)
	}
	return "[" + tag + "] " + vendorClean(title)
}

// vendorLines returns the message as cleaned plain-text lines: the body lines,
// then Device, Severity, optionally the time (UTC, RFC 3339, labelled in a report's language) and the panel URL.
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
		lines = append(lines, msg.timeLabel()+msg.At.UTC().Format(time.RFC3339))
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
// whole URL, its path, query, query values, fragment and userinfo, the latter
// also as decoded user name and password) and the given secrets replaced by
// "***". Callers pass a webhook token (the last path segment, escaped and
// decoded) explicitly, so a fixed segment such as Gotify's "message" stays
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
			olds = append(olds, vendorUserinfoParts(endpoint, u)...)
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

// vendorUserinfoParts lists the forms in which a URL's userinfo may be
// repeated: as written, as re-encoded by net/url, and decoded, each whole and
// split into user name and password.
func vendorUserinfoParts(raw string, u *url.URL) []string {
	if u.User == nil {
		return nil
	}
	parts := []string{u.User.Username()}
	if p, ok := u.User.Password(); ok {
		parts = append(parts, p)
	}
	written := []string{u.User.String()}
	if _, rest, ok := strings.Cut(raw, "://"); ok {
		authority := rest
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			authority = rest[:i]
		}
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			written = append(written, authority[:at])
		}
	}
	for _, w := range written {
		name, pass, _ := strings.Cut(w, ":")
		parts = append(parts, w, name, pass)
	}
	return parts
}

// vendorWebhookTokens returns the last path segment of a webhook URL, as
// written (escaped) and decoded: the token of a Discord or Slack webhook,
// which error text must never repeat in either form.
func vendorWebhookTokens(raw string) []string {
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	return []string{lastSegment(u.EscapedPath()), lastSegment(u.Path)}
}

// lastSegment is the part of a path after its last "/".
func lastSegment(p string) string {
	return p[strings.LastIndexByte(p, '/')+1:]
}
