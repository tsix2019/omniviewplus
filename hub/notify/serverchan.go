package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Server酱 (ServerChan): Turbo and Server酱³ (SC3) send keys.
//
// Turbo docs: https://sct.ftqq.com/docs/ and https://sct.ftqq.com/docs/getting-started/faq/
// POST https://sctapi.ftqq.com/<SendKey>.send with title (required, single
// line) and desp (Markdown body). A non-zero "code" in the JSON response is
// an error explained by "message".
//
// SC3 docs: https://doc.sc3.ft07.com/serverchan3/server/api
// Keys look like sctp<uid>t...; POST https://<uid>.push.ft07.com/send/<sendkey>.send
// with the same title / desp parameters; form encoding is supported. The docs
// give no response format, so it is read like Turbo's: non-2xx fails, and a
// JSON body with a non-zero code fails.
//
// Both are sent form-encoded, the format both documents support. The public
// docs state no title length limit; older Turbo docs said 32 characters, so
// the title is cut to 32 and repeated in full in desp. Only desp renders
// Markdown, so the alert text in desp (its title line included) is
// backslash-escaped (D17); the title parameter is plain text and is only
// D2-cleaned.
type serverchanChannel struct{}

type serverchanConfig struct {
	SendKey string `json:"sendkey"`
}

// Overridden in tests.
var (
	serverchanTurboBase = "https://sctapi.ftqq.com"
	serverchanSC3Base   = func(uid string) string { return "https://" + uid + ".push.ft07.com" }
)

var (
	serverchanKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	serverchanSC3Re = regexp.MustCompile(`^sctp(\d+)t`)
)

const serverchanTitleMax = 32

func init() { Register(serverchanChannel{}) }

func (serverchanChannel) Type() string { return "serverchan" }

// serverchanEndpoint returns the send URL for a key. The key becomes part of
// the URL path (and, for SC3, its uid part of the host name), so its
// character set is restricted. Errors never contain the key.
func serverchanEndpoint(sendkey string) (string, error) {
	if !serverchanKeyRe.MatchString(sendkey) {
		return "", errors.New("sendkey is required and may only contain letters, digits, '-' and '_' (at most 128)")
	}
	if strings.HasPrefix(sendkey, "sctp") {
		m := serverchanSC3Re.FindStringSubmatch(sendkey)
		if m == nil {
			return "", errors.New("sendkey starts with sctp but has no uid (expected sctp<uid>t...)")
		}
		return serverchanSC3Base(m[1]) + "/send/" + sendkey + ".send", nil
	}
	return serverchanTurboBase + "/" + sendkey + ".send", nil
}

func (serverchanChannel) Validate(raw json.RawMessage) error {
	var c serverchanConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	_, err := serverchanEndpoint(c.SendKey)
	return err
}

func (serverchanChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c serverchanConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	endpoint, err := serverchanEndpoint(c.SendKey)
	if err != nil {
		return fmt.Errorf("serverchan: %w", err)
	}
	fullTitle := vendorTitle(msg)
	title := vendorTrunc(strings.Join(strings.Fields(fullTitle), " "), serverchanTitleMax)
	// Markdown needs a blank line between paragraphs. The panel URL is the
	// operator's public_url, not alert text, and stays a plain link.
	paragraphs := []string{"**" + vendorMarkdown(fullTitle) + "**"}
	for _, l := range vendorLines(msg, true, false) {
		paragraphs = append(paragraphs, vendorMarkdown(l))
	}
	if msg.URL != "" {
		paragraphs = append(paragraphs, msg.URL)
	}
	form := url.Values{"title": {title}, "desp": {strings.Join(paragraphs, "\n\n")}}

	status, resp, err := vendorPost(ctx, endpoint, "application/x-www-form-urlencoded", nil, []byte(form.Encode()))
	if err != nil {
		return fmt.Errorf("serverchan: %w", err)
	}
	if status < 200 || status > 299 {
		return errVendorStatus("serverchan", status)
	}
	var r struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(resp, &r) == nil && r.Code != 0 {
		return fmt.Errorf("serverchan: code %d: %s", r.Code, vendorErrMsg(r.Message, endpoint, c.SendKey))
	}
	return nil
}
