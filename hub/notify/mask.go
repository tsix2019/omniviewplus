package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Mask replaces secret values in API responses. Submitting it back means "unchanged".
const Mask = "********"

var (
	secretKeys = map[string]bool{"secret": true, "password": true, "key": true, "bot_token": true, "token": true}
	urlKeys    = map[string]bool{"webhook": true, "url": true}
)

// maskURL hides the parts of a webhook address that carry credentials: the
// userinfo, the query string, the fragment and the last path segment (feishu
// keeps its token there). A URL without a path, or whose path ends in "/",
// keeps its path. A non-empty value that cannot be parsed is masked entirely.
func maskURL(s string) string {
	if s == "" {
		return ""
	}
	if _, err := url.Parse(s); err != nil {
		return Mask
	}
	base, frag, hasFrag := strings.Cut(s, "#")
	base, query, hasQuery := strings.Cut(base, "?")
	pathStart := 0
	if i := strings.Index(base, "://"); i >= 0 {
		pathStart = i + len("://")
		authEnd := len(base)
		if j := strings.IndexByte(base[pathStart:], '/'); j >= 0 {
			authEnd = pathStart + j
		}
		if at := strings.LastIndexByte(base[pathStart:authEnd], '@'); at >= 0 {
			base = base[:pathStart] + Mask + base[pathStart+at:]
			pathStart += len(Mask)
		}
	}
	if slash := strings.LastIndexByte(base[pathStart:], '/'); slash >= 0 && pathStart+slash+1 < len(base) {
		base = base[:pathStart+slash+1] + Mask
	}
	if hasQuery {
		if query != "" {
			query = Mask
		}
		base += "?" + query
	}
	if hasFrag {
		if frag != "" {
			frag = Mask
		}
		base += "#" + frag
	}
	return base
}

// MaskConfig returns a copy of a channel config that is safe to show to users.
func MaskConfig(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return json.RawMessage(`{}`)
	}
	for k, v := range m {
		s, ok := v.(string)
		if !ok || s == "" {
			continue
		}
		switch {
		case secretKeys[k]:
			m[k] = Mask
		case urlKeys[k]:
			m[k] = maskURL(s)
		}
	}
	out, _ := json.Marshal(m)
	return out
}

// MergeMasked resolves masked values in an update against the stored config.
func MergeMasked(newRaw, oldRaw json.RawMessage) (json.RawMessage, error) {
	var nm map[string]any
	if err := json.Unmarshal(newRaw, &nm); err != nil || nm == nil {
		return nil, errors.New("config must be a JSON object")
	}
	om := map[string]any{}
	if len(oldRaw) > 0 {
		_ = json.Unmarshal(oldRaw, &om)
	}
	for k, v := range nm {
		s, ok := v.(string)
		if !ok {
			continue
		}
		old, _ := om[k].(string)
		switch {
		case secretKeys[k] && s == Mask:
			if old == "" {
				return nil, fmt.Errorf("%s: a masked value was submitted but nothing is stored; enter the real value", k)
			}
			nm[k] = old
		case urlKeys[k] && strings.Contains(s, Mask):
			// Only the exact masked form of the stored address means "unchanged".
			if old == "" || maskURL(old) != s {
				return nil, fmt.Errorf("%s: the address changed; enter the full URL, including the masked parts", k)
			}
			nm[k] = old
		}
	}
	return json.Marshal(nm)
}
