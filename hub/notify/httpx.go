package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// httpClient never follows redirects: a redirect would replay the alert body and
// headers to another host, and a landing page could turn a failure into a 200.
// The Timeout is a backstop; callers also pass a context deadline.
var httpClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// decodeConfig decodes a channel config strictly: unknown fields are errors.
func decodeConfig(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return errors.New("invalid config: must be a JSON object")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("invalid config: trailing data")
	}
	return nil
}

// validateHTTPURL requires an http(s) URL with a host. Userinfo is accepted (some
// receivers use Basic auth) and internal targets are allowed because channels are
// admin-configured. The whole URL must be treated as a secret by MaskConfig (Task 8).
func validateHTTPURL(field, s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("%s must be an http or https URL", field)
	}
	return nil
}

// encodeJSON marshals without HTML escaping and without a trailing newline.
func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func postJSON(ctx context.Context, rawURL string, header http.Header, payload any) (int, []byte, error) {
	body, err := encodeJSON(payload)
	if err != nil {
		return 0, nil, err
	}
	return postBytes(ctx, rawURL, header, body)
}

// postBytes POSTs a JSON body and returns the status and up to 64 KiB of the response.
// Errors never contain the request URL, because channel URLs embed secrets.
func postBytes(ctx context.Context, rawURL string, header http.Header, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("invalid request URL")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "OmniViewPlus")
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
			// net/http parses Location before CheckRedirect runs and echoes it on failure.
			if strings.HasPrefix(err.Error(), "failed to parse Location header") {
				return 0, nil, errors.New("request failed: invalid redirect response")
			}
		}
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return 0, nil, errors.New("read response failed")
	}
	return resp.StatusCode, respBody, nil
}

// checkErrcode interprets the {"errcode":0,"errmsg":"ok"} convention.
func checkErrcode(name string, status int, body []byte) error {
	if status != http.StatusOK {
		return fmt.Errorf("%s: http %d", name, status)
	}
	var r struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return fmt.Errorf("%s: unexpected response", name)
	}
	if r.ErrCode != 0 {
		return fmt.Errorf("%s: errcode %d: %s", name, r.ErrCode, cleanErrMsg(r.ErrMsg))
	}
	return nil
}

// cleanErrMsg bounds a server-supplied message and flattens it to one line.
func cleanErrMsg(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
	return truncateBytes(s, 200)
}
