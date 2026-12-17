package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// AppType is the channel type of the phone app channel.
const AppType = store.AppChannelType

const (
	appBatch      = 100 // the relay accepts at most 100 messages per request
	appTitleRunes = 120
	appBodyRunes  = 180
	appMaxUserIDs = 100
	// The relay refuses a title over 256 bytes and a body over 1024 bytes
	// (relay/message.go), whatever their length in characters.
	appTitleBytes = 256
	appBodyBytes  = 1024
	// appMaxRequestBytes keeps each request under the relay's 256 KiB body
	// cap, with room to spare. Long FCM tokens (up to 4096 bytes) can make
	// 100 messages larger than that.
	appMaxRequestBytes = 240 << 10

	// appPostTimeout is how long the hub waits for the relay's answer to
	// one request. It must exceed the relay's own budget for a request
	// (relay.DefaultSendTimeout, 15 s): if the hub gave up first, the
	// relay would still deliver, the send would count as failed and the
	// dispatcher's retry would push to the same phones again.
	appPostTimeout = 20 * time.Second
	// appSendTimeout is the channel's whole budget for one Send, which can
	// take several requests. It replaces the dispatcher's 10 s default.
	appSendTimeout = 2 * time.Minute

	appGenericZH   = "有新的告警"
	appGenericEN   = "You have a new alert"
	appGenericName = "OmniViewPlus"
)

// ErrNoPushRelay is the validation error of an app channel that names no
// relay on a hub that has none built in.
var ErrNoPushRelay = errors.New("push relay is not configured: this hub has no built-in relay, so set relay to the address of a push relay, or use ntfy or Bark instead")

type appConfig struct {
	UserIDs []int64 `json:"user_ids"`
	Relay   string  `json:"relay"`
}

// The wire format of POST <relay>/v1/push (relay/message.go).
type relayMessage struct {
	Provider    string            `json:"provider"`
	Token       string            `json:"token"`
	Env         string            `json:"env,omitempty"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	Severity    string            `json:"severity,omitempty"`
	Data        map[string]string `json:"data"`
	CollapseKey string            `json:"collapse_key,omitempty"`
}

type relayRequest struct {
	Messages []relayMessage `json:"messages"`
}

type relayResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type relayResponse struct {
	Results []relayResult `json:"results"`
}

// AppChannel pushes alerts to paired phones through the push relay. Unlike
// the other channel types it holds state, the store: the phones and their
// push registrations live in mobile_devices. So it is not registered
// globally; ovp-hub adds it to its dispatcher with Dispatcher.Use.
type AppChannel struct {
	st           *store.Store
	defaultRelay string
}

// NewAppChannel returns the app channel. defaultRelay is used by channels
// whose config leaves relay empty (meta.PushRelayURL in ovp-hub).
func NewAppChannel(st *store.Store, defaultRelay string) *AppChannel {
	return &AppChannel{st: st, defaultRelay: strings.TrimSpace(defaultRelay)}
}

func (c *AppChannel) Type() string { return AppType }

// SendTimeout is the dispatcher's budget for one Send of this channel type:
// longer than the default, because each request waits appPostTimeout for
// the relay.
func (c *AppChannel) SendTimeout() time.Duration { return appSendTimeout }

func (c *AppChannel) Validate(raw json.RawMessage) error {
	_, _, err := c.decode(raw)
	return err
}

// AppRelay returns the relay field of an app channel config exactly as
// stored, or "" when it has none or cannot be decoded. Only an
// administrator may change it (hub/alert compares the submitted and the
// stored value); it is not the relay used when the channel falls back to
// the built-in one.
func AppRelay(raw json.RawMessage) string {
	var cfg appConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return ""
	}
	return cfg.Relay
}

func normalizeRelay(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }

// validateRelayURL accepts http(s)://host[:port][/path] only. The relay is
// shown unmasked in API responses, so user info, a query string or a
// fragment, which could carry credentials, are refused (B8).
func validateRelayURL(s string) error {
	bad := errors.New("relay must be an http(s)://host[:port][/path] address without user info, query or fragment")
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Opaque != "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") {
		return bad
	}
	return nil
}

// decode checks the config and returns it with the relay base URL to use.
func (c *AppChannel) decode(raw json.RawMessage) (appConfig, string, error) {
	var cfg appConfig
	if err := decodeConfig(raw, &cfg); err != nil {
		return cfg, "", err
	}
	if len(cfg.UserIDs) > appMaxUserIDs {
		return cfg, "", fmt.Errorf("user_ids takes at most %d users", appMaxUserIDs)
	}
	seen := map[int64]bool{}
	for _, id := range cfg.UserIDs {
		if id <= 0 || seen[id] {
			return cfg, "", errors.New("user_ids must be distinct user ids")
		}
		seen[id] = true
	}
	relay := strings.TrimSpace(cfg.Relay)
	if relay == "" {
		relay = c.defaultRelay
	}
	if relay == "" {
		return cfg, "", ErrNoPushRelay
	}
	if err := validateRelayURL(relay); err != nil {
		return cfg, "", err
	}
	return cfg, normalizeRelay(relay), nil
}

// Send pushes msg to the selected phones. It fails, so the dispatcher
// retries, only when no phone was reached and some failed for a reason other
// than an invalid token. After a partial success the failed phones are not
// retried: a retry would push to the reached phones again.
//
// When none of the channel's users has a phone with push turned on, Send
// fails permanently: a test send then says so, and an alert falls back to
// the other channels. When phones exist but the users' own filters (minimum
// severity, security events for administrators only) skip all of them,
// there is nothing to send and Send succeeds.
func (c *AppChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	if msg.Event == EventReport {
		// Reports are not pushed to phones (P5-f): a push cannot hold the
		// summary, and the default privacy mode would show only a generic
		// line. The dispatcher already skips this channel for reports.
		return nil
	}
	cfg, relay, err := c.decode(raw)
	if err != nil {
		return fmt.Errorf("%w: %v", errPermanent, err)
	}
	all, err := c.st.ListPushTargets(ctx, cfg.UserIDs)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return fmt.Errorf("%w: no paired phone has push notifications turned on", errPermanent)
	}
	targets := selectPhones(all, msg)
	if len(targets) == 0 {
		return nil
	}
	hub, err := c.st.HubInstanceID(ctx)
	if err != nil {
		return err
	}
	encoded := make([][]byte, len(targets))
	for i, t := range targets {
		if encoded[i], err = encodeJSON(buildPush(t, msg, hub)); err != nil {
			return err
		}
	}

	var delivered, invalid, failed int
	var lastErr error
	for _, b := range appBatches(encoded) {
		if dl, ok := ctx.Deadline(); ok && time.Until(dl) < appPostTimeout {
			// Not enough time left to wait for the relay's answer: a
			// request cut short would be delivered but count as failed.
			failed += b.end - b.start
			lastErr = errors.New("app: out of time before every request was sent")
			continue
		}
		results, err := c.post(ctx, relay, encoded[b.start:b.end])
		if err != nil {
			failed += b.end - b.start
			lastErr = err
			continue
		}
		for i, r := range results {
			switch {
			case r.OK:
				delivered++
			case r.Error == "invalid_token":
				invalid++
				t := targets[b.start+i]
				if err := c.st.ClearMobilePush(ctx, t.Provider, t.Token); err != nil {
					slog.Warn("notify: app: clear push token", "device", t.DeviceID, "err", err)
				}
			default: // rate_limited, provider_error: the token is kept
				failed++
			}
		}
	}
	slog.Info("notify: app push", "phones", len(targets), "delivered", delivered, "invalid_tokens", invalid, "failed", failed)
	if delivered == 0 && failed > 0 {
		if lastErr != nil {
			return lastErr
		}
		return fmt.Errorf("app: the relay delivered to none of %d phones", failed)
	}
	return nil
}

// PushAvailable reports whether an enabled app channel of this dispatcher
// would push to the user: one whose user_ids is empty (every user) or names
// the user, and whose relay, its own or the built-in one, is usable. Rules
// that name no channel, and security events, reach every enabled channel,
// so routing adds no further condition. A config that cannot be opened is
// skipped: it could not be sent either.
func (d *Dispatcher) PushAvailable(ctx context.Context, userID int64) (bool, error) {
	impl, ok := d.Channel(AppType)
	app, isApp := impl.(*AppChannel)
	if !ok || !isApp {
		return false, nil
	}
	channels, err := d.st.ListChannels(ctx)
	if err != nil {
		return false, err
	}
	for _, ch := range channels {
		if ch.Type != AppType || !ch.Enabled {
			continue
		}
		raw, err := d.box.Unseal(ch.ConfigEnc)
		if err != nil {
			continue
		}
		cfg, _, err := app.decode(raw)
		if err != nil {
			continue
		}
		if len(cfg.UserIDs) == 0 || slices.Contains(cfg.UserIDs, userID) {
			return true, nil
		}
	}
	return false, nil
}

// AppConfigWithoutUser returns an app channel config without userID in its
// user_ids, for when the user is deleted: SQLite can give the id to the next
// new user, who would otherwise inherit the pushes. changed is false when
// the list did not name the user. empty is true when the list named only
// that user: the result means "every user" then, so the caller must disable
// the channel rather than widen it.
func AppConfigWithoutUser(raw json.RawMessage, userID int64) (out json.RawMessage, changed, empty bool, err error) {
	var cfg appConfig
	if err := decodeConfig(raw, &cfg); err != nil {
		return nil, false, false, err
	}
	if !slices.Contains(cfg.UserIDs, userID) {
		return nil, false, false, nil
	}
	cfg.UserIDs = slices.DeleteFunc(cfg.UserIDs, func(id int64) bool { return id == userID })
	out, err = json.Marshal(cfg)
	return out, true, len(cfg.UserIDs) == 0, err
}

type appSpan struct{ start, end int }

// appBatches splits the encoded messages into requests of at most appBatch
// messages and appMaxRequestBytes bytes.
func appBatches(encoded [][]byte) []appSpan {
	const envelope = len(`{"messages":[]}`)
	var out []appSpan
	start, size := 0, envelope
	for i, m := range encoded {
		if i > start && (i-start == appBatch || size+1+len(m) > appMaxRequestBytes) {
			out = append(out, appSpan{start, i})
			start, size = i, envelope
		}
		if i > start {
			size++ // the comma
		}
		size += len(m)
	}
	return append(out, appSpan{start, len(encoded)})
}

// post sends one request. Its errors never contain the relay's answer, which
// could repeat a push token. A 400 or 413 answer is permanent: the relay
// refuses the same request again (an older or stricter relay than this hub
// expects).
func (c *AppChannel) post(ctx context.Context, relay string, msgs [][]byte) ([]relayResult, error) {
	ctx, cancel := context.WithTimeout(ctx, appPostTimeout)
	defer cancel()
	var body bytes.Buffer
	body.WriteString(`{"messages":[`)
	body.Write(bytes.Join(msgs, []byte(",")))
	body.WriteString(`]}`)
	status, resp, err := postBytes(ctx, relay+"/v1/push", nil, body.Bytes())
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	if status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge {
		return nil, fmt.Errorf("%w: app: relay refused the request (http %d)", errPermanent, status)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("app: relay answered http %d", status)
	}
	var out relayResponse
	if err := json.Unmarshal(resp, &out); err != nil || len(out.Results) != len(msgs) {
		return nil, errors.New("app: unexpected relay response")
	}
	return out.Results, nil
}

// selectPhones applies the per-phone filters: security events reach the
// administrators only, test messages every phone, everything else the
// phones whose minimum severity the message meets.
func selectPhones(all []store.PushTarget, msg Message) []store.PushTarget {
	var out []store.PushTarget
	for _, t := range all {
		switch msg.Event {
		case EventSecurity:
			if t.UserRole != "admin" {
				continue
			}
		case EventTest:
		default:
			if !SeverityAtLeast(msg.Severity, t.MinSeverity) {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// buildPush makes the relay message for one phone. Unless the phone asked
// for full content, nothing about the alert leaves the hub except its id.
// The app shows title and body as plain text.
func buildPush(t store.PushTarget, msg Message, hub string) relayMessage {
	m := relayMessage{
		Provider: t.Provider,
		Token:    t.Token,
		Env:      t.Env,
		Data:     map[string]string{"hub": hub, "event": msg.Event},
	}
	if t.Provider == "apns" && m.Env == "" {
		m.Env = "production"
	}
	if msg.AlertID > 0 {
		id := strconv.FormatInt(msg.AlertID, 10)
		m.Data["alert_id"] = id
		m.CollapseKey = "alert-" + id
	}
	if t.Privacy != "full" {
		// The account's language: Simplified Chinese for zh-CN and zh-TW (phase 6
		// item 2), English otherwise. An
		// account that follows the browser (locale "") gets English, the web
		// panel's default when the browser asks for neither language; the
		// hub cannot see the browser.
		m.Title = appGenericName
		m.Body = appGenericEN
		if t.UserLocale == "zh-CN" || t.UserLocale == "zh-TW" {
			m.Body = appGenericZH
		}
		return m
	}
	m.Title = truncateText(msg.Subject(), appTitleRunes, appTitleBytes)
	body := msg.Body
	if strings.TrimSpace(body) == "" {
		body = msg.Device
	}
	m.Body = truncateText(strings.Join(strings.Fields(body), " "), appBodyRunes, appBodyBytes)
	if ValidSeverity(msg.Severity) {
		m.Severity = msg.Severity
	}
	return m
}

// truncateText makes s valid UTF-8 and keeps at most maxRunes characters
// and maxBytes bytes, ending in "…" when cut.
func truncateText(s string, maxRunes, maxBytes int) string {
	s = strings.ToValidUTF8(s, string(utf8.RuneError))
	if utf8.RuneCountInString(s) <= maxRunes && len(s) <= maxBytes {
		return s
	}
	const ellipsis = "…"
	n, size := 0, len(ellipsis)
	for _, r := range s {
		l := utf8.RuneLen(r)
		if n+1 > maxRunes-1 || size+l > maxBytes {
			break
		}
		n++
		size += l
	}
	return string([]rune(s)[:n]) + ellipsis
}
