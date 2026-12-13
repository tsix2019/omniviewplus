package relay

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	APNsProductionURL = "https://api.push.apple.com"
	APNsSandboxURL    = "https://api.sandbox.push.apple.com"
	// DefaultAPNsTopic is the bundle id of the OmniViewPlus app.
	DefaultAPNsTopic = "com.tsix2019.omniviewplus"
	// APNsCategoryFired is the notification category of a fired alert; the
	// app registers an "acknowledge" action for it.
	APNsCategoryFired = "OVP_ALERT_FIRED"

	apnsTokenRefresh = 50 * time.Minute // Apple: at least every 60 minutes
	apnsTokenMinAge  = 20 * time.Minute // Apple: at most every 20 minutes
	apnsMaxPayload   = 4096
	apnsExpiry       = time.Hour
)

// APNsConfig configures the APNs sender.
type APNsConfig struct {
	KeyID  string // 10-character key id of the .p8 key
	TeamID string // 10-character team id
	Topic  string // bundle id; DefaultAPNsTopic when empty
	Key    *ecdsa.PrivateKey
	Client *http.Client // NewHTTP2Client() when nil

	ProductionURL, SandboxURL string // the Apple hosts when empty; tests point them elsewhere
}

// APNs sends alert notifications through the APNs provider API with
// token-based authentication.
type APNs struct {
	cfg APNsConfig
	clk clock.Clock

	mu     sync.Mutex
	jwt    string
	issued time.Time
	stale  bool
}

// NewAPNs fills in the defaults of cfg and returns the sender.
func NewAPNs(cfg APNsConfig, clk clock.Clock) *APNs {
	if cfg.Topic == "" {
		cfg.Topic = DefaultAPNsTopic
	}
	if cfg.Client == nil {
		cfg.Client = NewHTTP2Client()
	}
	if cfg.ProductionURL == "" {
		cfg.ProductionURL = APNsProductionURL
	}
	if cfg.SandboxURL == "" {
		cfg.SandboxURL = APNsSandboxURL
	}
	return &APNs{cfg: cfg, clk: clk}
}

// providerToken returns the current JWT, signing a new one when it is 50
// minutes old, or when APNs rejected it and it is at least 20 minutes old.
func (a *APNs) providerToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clk.Now()
	age := now.Sub(a.issued)
	if a.jwt != "" && age < apnsTokenRefresh && !(a.stale && age >= apnsTokenMinAge) {
		return a.jwt, nil
	}
	tok, err := signES256(a.cfg.Key,
		map[string]string{"alg": "ES256", "kid": a.cfg.KeyID},
		map[string]any{"iss": a.cfg.TeamID, "iat": now.Unix()})
	if err != nil {
		return "", err
	}
	a.jwt, a.issued, a.stale = tok, now, false
	return tok, nil
}

func (a *APNs) markStale() {
	a.mu.Lock()
	a.stale = true
	a.mu.Unlock()
}

func interruptionLevel(severity string) string {
	switch severity {
	case "critical":
		return "time-sensitive"
	case "info":
		return "passive"
	default:
		return "active"
	}
}

func apnsPayload(m *Message) ([]byte, error) {
	aps := map[string]any{
		"alert":              map[string]string{"title": m.Title, "body": m.Body},
		"sound":              "default",
		"interruption-level": interruptionLevel(m.Severity),
	}
	if hub := m.Data["hub"]; hub != "" {
		aps["thread-id"] = hub
	}
	if m.Data["event"] == "fired" && m.Data["alert_id"] != "" {
		aps["category"] = APNsCategoryFired
	}
	out := map[string]any{"aps": aps}
	for k, v := range m.Data { // custom keys sit next to aps
		if k != "aps" { // Check refuses it; never let data replace aps
			out[k] = v
		}
	}
	return marshalJSON(out)
}

// Send delivers one checked message to APNs.
func (a *APNs) Send(ctx context.Context, m *Message) error {
	payload, err := apnsPayload(m)
	if err != nil {
		return err
	}
	if len(payload) > apnsMaxPayload {
		return NewProviderError(0, "PayloadTooLarge", nil)
	}
	token, err := a.providerToken()
	if err != nil {
		return err
	}
	base := a.cfg.ProductionURL
	if m.Env == "sandbox" {
		base = a.cfg.SandboxURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/3/device/"+strings.ToLower(m.Token), bytes.NewReader(payload))
	if err != nil {
		return errors.New("apns: cannot build the request")
	}
	priority := "10"
	if m.Severity == "info" {
		priority = "5"
	}
	h := req.Header
	h.Set("Authorization", "bearer "+token)
	h.Set("Apns-Topic", a.cfg.Topic)
	h.Set("Apns-Push-Type", "alert")
	h.Set("Apns-Priority", priority)
	h.Set("Apns-Expiration", strconv.FormatInt(a.clk.Now().Add(apnsExpiry).Unix(), 10))
	if m.CollapseKey != "" {
		h.Set("Apns-Collapse-Id", m.CollapseKey)
	}
	h.Set("Content-Type", "application/json")

	resp, err := a.cfg.Client.Do(req)
	if err != nil {
		return errors.New("apns: request failed") // the error text would contain the URL, which holds the device token
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var e struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &e)
	var cause error
	switch e.Reason {
	// Only answers about this one token retire it. DeviceTokenNotForTopic
	// is deliberately absent (P4-k): APNs gives it for every token when the
	// relay's topic or team does not match the app, and mapping it to
	// ErrInvalidToken would make every hub drop every phone's token over
	// one relay misconfiguration. It stays a plain provider error.
	case "BadDeviceToken", "Unregistered", "ExpiredToken":
		cause = ErrInvalidToken
	case "TooManyRequests":
		cause = ErrThrottled
	case "ExpiredProviderToken", "InvalidProviderToken":
		a.markStale()
	}
	if resp.StatusCode == http.StatusGone {
		cause = ErrInvalidToken
	}
	return NewProviderError(resp.StatusCode, e.Reason, cause)
}
