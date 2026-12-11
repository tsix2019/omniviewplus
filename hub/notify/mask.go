package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
)

// Mask replaces secret values in API responses. Submitting it back means "unchanged".
const Mask = "********"

// Key sets. encoding/json matches struct fields case-insensitively (Unicode
// simple folding), so "PASSWORD" or "paſſword" decode into Password; keys are
// therefore compared with strings.EqualFold, which uses the same folding.
//
// The ntfy topic is deliberately not masked: admins need it to subscribe.
var (
	secretKeys = []string{"secret", "password", "key", "bot_token", "token", "sendkey"}
	urlKeys    = []string{"webhook", "url", "server", "api_base"}
	// destKeys decide where a channel sends to. A restored secret must not be
	// combined with a changed destination.
	destKeys = []string{"webhook", "url", "server", "api_base", "host", "port", "username"}
)

// optionalURLKeys may be absent or empty to select the channel's default.
var optionalURLKeys = []string{"server", "api_base"}

// checkCanonicalKeys rejects objects that two keys fold together ("host" and
// "hoſt" decode into the same field, the last one winning) and keys that fold
// to a known secret, URL or destination name without being byte-equal to it.
func checkCanonicalKeys(m map[string]any) error {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i, a := range keys {
		for _, b := range keys[i+1:] {
			if strings.EqualFold(a, b) {
				return errors.New("config has duplicate keys that differ only in case")
			}
		}
		for _, set := range [][]string{secretKeys, urlKeys, destKeys} {
			for _, c := range set {
				if a != c && strings.EqualFold(a, c) {
					return errors.New("config has a non-canonical key; use the exact lowercase field name")
				}
			}
		}
	}
	return nil
}

func hasKey(set []string, k string) bool {
	for _, s := range set {
		if strings.EqualFold(s, k) {
			return true
		}
	}
	return false
}

// lookupFold finds k in m, preferring an exact match, then any case variant.
func lookupFold(m map[string]any, k string) (any, bool) {
	if v, ok := m[k]; ok {
		return v, true
	}
	for mk, v := range m {
		if strings.EqualFold(mk, k) {
			return v, true
		}
	}
	return nil, false
}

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
		switch {
		case hasKey(secretKeys, k):
			if v != nil && v != "" {
				m[k] = Mask
			}
		case hasKey(urlKeys, k):
			if s, ok := v.(string); ok && s != "" {
				m[k] = maskURL(s)
			}
		}
	}
	out, _ := encodeJSON(m)
	return out
}

// MergeMasked resolves masked values in an update against the stored config.
// When a stored secret is restored, every destination field must still equal
// the stored one, so a saved secret can never be sent to a new place.
func MergeMasked(newRaw, oldRaw json.RawMessage) (json.RawMessage, error) {
	var nm map[string]any
	if err := json.Unmarshal(newRaw, &nm); err != nil || nm == nil {
		return nil, errors.New("config must be a JSON object")
	}
	om := map[string]any{}
	if len(oldRaw) > 0 {
		_ = json.Unmarshal(oldRaw, &om)
	}
	if err := checkCanonicalKeys(nm); err != nil {
		return nil, err
	}
	restored := false
	for k, v := range nm {
		s, ok := v.(string)
		if !ok {
			continue
		}
		oldV, _ := lookupFold(om, k)
		old, _ := oldV.(string)
		switch {
		case hasKey(secretKeys, k) && s == Mask:
			if old == "" {
				return nil, fmt.Errorf("%s: a masked value was submitted but nothing is stored; enter the real value", k)
			}
			nm[k] = old
			restored = true
		case hasKey(secretKeys, k) && strings.Contains(s, Mask):
			return nil, fmt.Errorf("%s: partially masked secret; enter the real value", k)
		case hasKey(urlKeys, k) && strings.Contains(s, Mask):
			// Only the exact masked form of the stored address means "unchanged".
			if old == "" || maskURL(old) != s {
				return nil, fmt.Errorf("%s: the address changed; enter the full URL, including the masked parts", k)
			}
			nm[k] = old
		}
	}
	if restored {
		for _, d := range destKeys {
			nv, nok := lookupFold(nm, d)
			ov, ook := lookupFold(om, d)
			if hasKey(optionalURLKeys, d) {
				// Absent and "" both mean "use the default".
				if !nok {
					nv, nok = "", true
				}
				if !ook {
					ov, ook = "", true
				}
			}
			if nok != ook || !reflect.DeepEqual(nv, ov) {
				return nil, fmt.Errorf("%s changed: re-enter the secret when changing where the channel sends", d)
			}
		}
	}
	return encodeJSON(nm)
}
