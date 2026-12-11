package alert

import "strconv"

// pickMostSpecific returns the rules that apply to a device at the most specific
// scope level that has any: device, then the device's group, then global.
// All rules of that level are returned, in their original order, so several
// rules on the same metric (e.g. a warning and a critical threshold) can coexist.
// deviceID 0 means "no device" (an alert whose device_id is NULL): then no
// device rule matches, and with an empty group only global rules are returned.
func pickMostSpecific[R any](rules []R, scope func(R) (scopeType, scopeValue string), deviceID int64, group string) []R {
	var device, grp, global []R
	id := strconv.FormatInt(deviceID, 10)
	for _, r := range rules {
		typ, value := scope(r)
		switch {
		case typ == "device" && deviceID != 0 && value == id:
			device = append(device, r)
		case typ == "group" && group != "" && value == group:
			grp = append(grp, r)
		case typ == "global":
			global = append(global, r)
		}
	}
	switch {
	case len(device) > 0:
		return device
	case len(grp) > 0:
		return grp
	default:
		return global
	}
}
