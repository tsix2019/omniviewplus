package relay

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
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
	fcmErrorType   = "type.googleapis.com/google.firebase.fcm.v1.FcmError"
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
		return nil, nil, fmt.Errorf("relay: service account file: %w", err)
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

	mu      sync.Mutex
	access  string
	expires time.Time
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

// accessToken returns an OAuth 2.0 access token, exchanging a fresh signed
// JWT for one when the cached token expires within five minutes.
func (f *FCM) accessToken(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.clk.Now()
	if f.access != "" && now.Before(f.expires.Add(-fcmTokenMargin)) {
		return f.access, nil
	}
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	if kid := f.cfg.Account.PrivateKeyID; kid != "" {
		header["kid"] = kid
	}
	iat := now.Unix()
	assertion, err := signRS256(f.cfg.Key, header, map[string]any{
		"iss": f.cfg.Account.ClientEmail, "scope": FCMScope, "aud": GoogleTokenURL, "iat": iat, "exp": iat + 3600,
	})
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("fcm: cannot build the token request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := f.cfg.Client.Do(req)
	if err != nil {
		return "", errors.New("fcm: token request failed")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &tr) != nil || tr.AccessToken == "" || tr.ExpiresIn <= 0 {
		return "", NewProviderError(resp.StatusCode, "oauth_token", nil)
	}
	f.access, f.expires = tr.AccessToken, now.Add(time.Duration(tr.ExpiresIn)*time.Second)
	return f.access, nil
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
	body, err := json.Marshal(map[string]fcmMessage{"message": buildFCM(m)})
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
	case "UNREGISTERED", "SENDER_ID_MISMATCH":
		return reason, ErrInvalidToken
	case "QUOTA_EXCEEDED":
		return reason, ErrThrottled
	}
	return reason, nil
}
