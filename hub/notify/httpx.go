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
	"reflect"
	"sort"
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

// configKeys returns the top-level keys of a JSON object in order, duplicates
// included. ok is false when raw is not a well-formed JSON object.
func configKeys(raw json.RawMessage) (keys []string, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	for dec.More() {
		t, err := dec.Token()
		k, isStr := t.(string)
		if err != nil || !isStr {
			return nil, false
		}
		keys = append(keys, k)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, false
		}
	}
	return keys, true
}

// canonicalFieldNames lists the JSON names of the exported fields of the struct v points to.
func canonicalFieldNames(v any) map[string]bool {
	names := map[string]bool{}
	t := reflect.TypeOf(v)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return names
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		names[name] = true
	}
	return names
}

// decodeConfig decodes a channel config strictly: unknown fields, keys that
// are not byte-equal to a field's JSON name (encoding/json would match them
// case-insensitively, e.g. "hoſt") and duplicate keys are errors.
func decodeConfig(raw json.RawMessage, v any) error {
	if keys, ok := configKeys(raw); ok {
		names := canonicalFieldNames(v)
		seen := map[string]bool{}
		for _, k := range keys {
			if !names[k] || seen[k] {
				return errors.New("invalid config: unknown, duplicate or non-canonical field")
			}
			seen[k] = true
		}
	}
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
		return 0, nil, scrubError(rawURL, "request failed: "+err.Error(), err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return 0, nil, scrubError(rawURL, "read response failed", nil)
	}
	return resp.StatusCode, respBody, nil
}

// checkErrcode interprets the {"errcode":0,"errmsg":"ok"} convention. The
// errmsg is scrubbed of the endpoint's secret parts and of secrets.
func checkErrcode(name string, status int, body []byte, endpoint string, secrets ...string) error {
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
		return fmt.Errorf("%s: errcode %d: %s", name, r.ErrCode, vendorErrMsg(r.ErrMsg, endpoint, secrets...))
	}
	return nil
}

// cleanErrMsg bounds a server-supplied message, flattens it to one line and
// removes control and bidi characters. Use vendorErrMsg when the message may
// repeat a secret.
func cleanErrMsg(s string) string { return vendorErrMsg(s, "") }

// scrubbedError carries text with URL parts removed. It wraps nothing except the
// context sentinels, so no un-scrubbed error survives for errors.Is/As to reach.
type scrubbedError struct {
	msg  string
	wrap error
}

func (e *scrubbedError) Error() string { return e.msg }
func (e *scrubbedError) Unwrap() error { return e.wrap }

// scrubError is a defence-in-depth pass: whatever wording net/http or a transport
// uses, parts of the request URL (which embed secrets) are replaced with "***".
func scrubError(rawURL, text string, orig error) error {
	olds := []string{rawURL}
	if u, err := url.Parse(rawURL); err == nil {
		if u.RawQuery != "" {
			olds = append(olds, u.RawQuery)
		}
		for _, p := range []string{u.EscapedPath(), u.Path} {
			if len(p) > 1 {
				olds = append(olds, p)
			}
		}
		for _, vs := range u.Query() {
			for _, v := range vs {
				if v != "" {
					olds = append(olds, v)
				}
			}
		}
		if u.User != nil {
			if s := u.User.String(); s != "" {
				olds = append(olds, s)
			}
		}
	}
	// Longest first so a full URL is replaced before the pieces inside it.
	sort.SliceStable(olds, func(i, j int) bool { return len(olds[i]) > len(olds[j]) })
	pairs := make([]string, 0, 2*len(olds))
	for _, o := range olds {
		pairs = append(pairs, o, "***")
	}
	e := &scrubbedError{msg: strings.NewReplacer(pairs...).Replace(text)}
	switch {
	case errors.Is(orig, context.DeadlineExceeded):
		e.wrap = context.DeadlineExceeded
	case errors.Is(orig, context.Canceled):
		e.wrap = context.Canceled
	}
	return e
}
