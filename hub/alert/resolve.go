package alert

import (
	"sort"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

type ruleKey struct{ kind, metric string }

// specificity ranks how specifically a rule targets a device: 3 device, 2 group,
// 1 global, 0 does not apply.
func specificity(r *store.AlertRule, dev *store.Device) int {
	return scopeSpecificity(r.ScopeType, r.ScopeValue, dev)
}

// scopeSpecificity is specificity for a bare rule scope. The escalator uses
// it too, so that both resolve rules the same way.
func scopeSpecificity(scopeType, scopeValue string, dev *store.Device) int {
	switch scopeType {
	case "device":
		if scopeValue == strconv.FormatInt(dev.ID, 10) {
			return 3
		}
	case "group":
		if dev.Group != "" && scopeValue == dev.Group {
			return 2
		}
	case "global":
		return 1
	}
	return 0
}

// effectiveRules returns the rules that apply to one device. For each
// (kind, metric) these are all enabled rules at the most specific scope level
// that has any (device > group > global); rules of the same (kind, metric) at
// lower levels are overridden completely. Rules sharing a level are all
// returned and evaluated independently, for example a warning and a critical
// threshold on the same metric. The result is sorted by id.
func effectiveRules(rules []store.AlertRule, dev *store.Device) []store.AlertRule {
	top := map[ruleKey]int{} // highest specificity seen per (kind, metric)
	for i := range rules {
		r := &rules[i]
		if !r.Enabled {
			continue
		}
		k := ruleKey{r.Kind, r.Metric}
		if s := specificity(r, dev); s > top[k] {
			top[k] = s
		}
	}
	out := make([]store.AlertRule, 0, len(top))
	for i := range rules {
		r := &rules[i]
		if !r.Enabled {
			continue
		}
		if s := specificity(r, dev); s > 0 && s == top[ruleKey{r.Kind, r.Metric}] {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

// silenced reports whether an active silence covers the device (probeID 0)
// or one of its probes at now.
func silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool {
	for i := range silences {
		if SilenceMatches(&silences[i], dev, probeID) && SilenceActive(&silences[i], now) {
			return true
		}
	}
	return false
}
