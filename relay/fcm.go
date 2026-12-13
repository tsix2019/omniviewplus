package relay

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	FCMScope       = "https://www.googleapis.com/auth/firebase.messaging"
	GoogleTokenURL = "https://oauth2.googleapis.com/token"
	FCMBaseURL     = "https://fcm.googleapis.com"
	// Android notification channels the app creates.
	AndroidChannelAlerts   = "ovp_alerts"
	AndroidChannelCritical = "ovp_critical"

	fcmTTL         = "3600s"
	fcmTokenMargin = 5 * time.Minute
	// fcmTokenTimeout bounds one shared token exchange; it runs under its
	// own context, not that of the send that started it.
	fcmTokenTimeout = 15 * time.Second
	// fcmTokenBackoff is how long a failed exchange is not retried: while
	// Google refuses the assertion every message fails at once instead of
	// signing and posting again.
	fcmTokenBackoff = 30 * time.Second
	fcmErrorType    = "type.googleapis.com/google.firebase.fcm.v1.FcmError"
)

// ServiceAccount holds the fields of a Google service account key file
// that the relay uses.
type ServiceAccount struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	ClientEmail  string `json:"client_email"`
}

// ParseServiceAccount reads a service account key file (JSON).
func ParseServiceAccount(data []byte) (*ServiceAccount, *rsa.PrivateKey, error) {
	var sa ServiceAccount
	if err := json.Unmarshal(data, &sa); err != nil {
		// Not %w: a syntax error quotes input, which may be key material.
		return nil, nil, errors.New("relay: service account file is not valid JSON")
	}
	if sa.Type != "service_account" || sa.ProjectID == "" || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, nil, errors.New("relay: not a service account key file (type service_account, project_id, client_email and private_key are required)")
	}
	key, err := ParseRSAPrivateKeyPEM([]byte(sa.PrivateKey))
	if err != nil {
		return nil, nil, err
	}
	return &sa, key, nil
}

// FCMConfig configures the FCM sender.
type FCMConfig struct {
	Account *ServiceAccount
	Key     *rsa.PrivateKey
	Client  *http.Client // NewHTTP2Client() when nil

	TokenURL, BaseURL string // the Google hosts when empty; tests point them elsewhere
}

// FCM sends notifications through the FCM HTTP v1 API.
type FCM struct {
	cfg FCMConfig
	clk clock.Clock

	mu       sync.Mutex
	access   string
	expires  time.Time
	inflight *tokenFetch // the exchange under way, if any
	failErr  error       // the last failed exchange's error, returned until failEnd
	failEnd  time.Time
}

// tokenFetch is one shared token exchange; access and err are set before
// done is closed.
type tokenFetch struct {
	done   chan struct{}
	access string
	err    error
}

// NewFCM fills in the defaults of cfg and returns the sender.
func NewFCM(cfg FCMConfig, clk clock.Clock) *FCM {
	if cfg.Client == nil {
		cfg.Client = NewHTTP2Client()
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = GoogleTokenURL
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = FCMBaseURL
	}
	return &FCM{cfg: cfg, clk: clk}
}

// accessToken returns an OAuth 2.0 access token. When the cached one
// expires within five minutes it joins (or starts) one shared exchange,
// which runs under its own bounded context, so a caller that gives up
// neither cancels it for the others nor holds anyone up: each waiter stops
// when its own ctx ends. A failed exchange is not retried for
// fcmTokenBackoff; until then its error is returned at once.
func (f *FCM) accessToken(ctx context.Context) (string, error) {
	f.mu.Lock()
	now := f.clk.Now()
	if f.access != "" && now.Before(f.expires.Add(-fcmTokenMargin)) {
		access := f.access
		f.mu.Unlock()
		return access, nil
	}
	if f.failErr != nil && now.Before(f.failEnd) {
		err := f.failErr
		f.mu.Unlock()
		return "", err
	}
	fl := f.inflight
	if fl == nil {
		fl = &tokenFetch{done: make(chan struct{})}
		f.inflight = fl
		go f.exchange(fl)
	}
	f.mu.Unlock()
	select {
	case <-fl.done:
		return fl.access, fl.err
	case <-ctx.Done():
		return "", errors.New("fcm: gave up waiting for the access token")
	}
}

// exchange runs one token exchange and publishes its outcome to the cache
// and to everyone waiting on fl.
func (f *FCM) exchange(fl *tokenFetch) {
	ctx, cancel := context.WithTimeout(context.Background(), fcmTokenTimeout)
	defer cancel()
	now := f.clk.Now()
	access, lifetime, err := f.fetchTokenSafely(ctx, now)
	f.mu.Lock()
	if err == nil {
		f.access, f.expires, f.failErr = access, now.Add(lifetime), nil
	} else {
		f.failErr, f.failEnd = err, f.clk.Now().Add(fcmTokenBackoff)
	}
	f.inflight = nil
	f.mu.Unlock()
	fl.access, fl.err = access, err
	close(fl.done)
}

// fetchTokenSafely is fetchToken with a recover: the exchange goroutine is
// outside the server's per-send recover, so a panic here would end the
// process and leave the waiters hanging. The panic value is dropped.
func (f *FCM) fetchTokenSafely(ctx context.Context, now time.Time) (access string, lifetime time.Duration, err error) {
	defer func() {
		if recover() != nil {
			access, lifetime, err = "", 0, errors.New("fcm: token exchange failed")
		}
	}()
	return f.fetchToken(ctx, now)
}

// fetchToken signs a JWT assertion issued at now and exchanges it for an
// access token. Its errors are fixed texts or a ProviderError.
func (f *FCM) fetchToken(ctx context.Context, now time.Time) (string, time.Duration, error) {
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	if kid := f.cfg.Account.PrivateKeyID; kid != "" {
		header["kid"] = kid
	}
	iat := now.Unix()
	assertion, err := signRS256(f.cfg.Key, header, map[string]any{
		"iss": f.cfg.Account.ClientEmail, "scope": FCMScope, "aud": GoogleTokenURL, "iat": iat, "exp": iat + 3600,
	})
	if err != nil {
		return "", 0, NewProviderError(0, "oauth_token", nil)
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, errors.New("fcm: cannot build the token request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := f.cfg.Client.Do(req)
	if err != nil {
		return "", 0, errors.New("fcm: token request failed")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &tr) != nil || tr.AccessToken == "" || tr.ExpiresIn <= 0 {
		return "", 0, NewProviderError(resp.StatusCode, "oauth_token", nil)
	}
	return tr.AccessToken, time.Duration(tr.ExpiresIn) * time.Second, nil
}

func (f *FCM) dropAccess() {
	f.mu.Lock()
	f.access = ""
	f.mu.Unlock()
}

type fcmNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type fcmAndroidNotification struct {
	ChannelID string `json:"channel_id"`
	Tag       string `json:"tag,omitempty"`
}

type fcmAndroid struct {
	CollapseKey  string                 `json:"collapse_key,omitempty"`
	Priority     string                 `json:"priority"`
	TTL          string                 `json:"ttl"`
	Notification fcmAndroidNotification `json:"notification"`
}

type fcmMessage struct {
	Token        string            `json:"token"`
	Notification fcmNotification   `json:"notification"`
	Data         map[string]string `json:"data,omitempty"`
	Android      fcmAndroid        `json:"android"`
}

func buildFCM(m *Message) fcmMessage {
	data := make(map[string]string, len(m.Data)+1)
	for k, v := range m.Data {
		data[k] = v
	}
	if m.Severity != "" {
		data["severity"] = m.Severity
	}
	priority, channel := "HIGH", AndroidChannelAlerts
	if m.Severity == "info" {
		priority = "NORMAL"
	}
	if m.Severity == "critical" {
		channel = AndroidChannelCritical
	}
	return fcmMessage{
		Token:        m.Token,
		Notification: fcmNotification{Title: m.Title, Body: m.Body},
		Data:         data,
		Android: fcmAndroid{
			CollapseKey:  m.CollapseKey,
			Priority:     priority,
			TTL:          fcmTTL,
			Notification: fcmAndroidNotification{ChannelID: channel, Tag: m.CollapseKey},
		},
	}
}

// Send delivers one checked message through FCM.
func (f *FCM) Send(ctx context.Context, m *Message) error {
	access, err := f.accessToken(ctx)
	if err != nil {
		return err
	}
	body, err := marshalJSON(map[string]fcmMessage{"message": buildFCM(m)})
	if err != nil {
		return err
	}
	endpoint := f.cfg.BaseURL + "/v1/projects/" + url.PathEscape(f.cfg.Account.ProjectID) + "/messages:send"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("fcm: cannot build the request")
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.cfg.Client.Do(req)
	if err != nil {
		return errors.New("fcm: request failed")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusUnauthorized {
		f.dropAccess()
	}
	reason, cause := fcmReason(raw)
	return NewProviderError(resp.StatusCode, reason, cause)
}

// fcmReason extracts the FCM error code and maps it to the relay's errors.
func fcmReason(body []byte) (string, error) {
	var e struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				Type      string `json:"@type"`
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	reason := e.Error.Status
	for _, d := range e.Error.Details {
		if d.Type == fcmErrorType && d.ErrorCode != "" {
			reason = d.ErrorCode
			break
		}
	}
	switch reason {
	// Only UNREGISTERED retires the token. SENDER_ID_MISMATCH is
	// deliberately absent (P4-k): FCM gives it for every token when the
	// relay's service account belongs to another Firebase project than the
	// app, and mapping it to ErrInvalidToken would make every hub drop every
	// phone's token over one relay misconfiguration.
	case "UNREGISTERED":
		return reason, ErrInvalidToken
	case "QUOTA_EXCEEDED":
		return reason, ErrThrottled
	}
	return reason, nil
}
