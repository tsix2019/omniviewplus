package deep

import (
	"os/user"
	"strings"
)

// Privileges are the opt-in grants chosen at install time
// (`ovp-agent install --enable-docker` / `--enable-smart`). Both make the
// agent's service user root-equivalent, so both are off by default and the
// unit then keeps phase 1's hardening: no groups, no capabilities.
type Privileges struct {
	Docker bool // SupplementaryGroups=docker (container runtime socket)
	Smart  bool // SupplementaryGroups=disk plus CAP_SYS_RAWIO and CAP_SYS_ADMIN (NVMe)
}

// smartCaps are what smartctl needs: CAP_SYS_RAWIO for SATA/SAS pass-through,
// CAP_SYS_ADMIN for NVMe admin commands.
var smartCaps = []string{"CAP_SYS_RAWIO", "CAP_SYS_ADMIN"}

// SystemdLines returns the capability and group directives for the [Service]
// section of the agent's unit. The capability lines are always returned (empty
// without --enable-smart) so they replace the unit's existing ones. Groups are
// only listed when they exist, because systemd refuses to start a unit that
// names an unknown group. groupExists is passed in so callers stay hermetic.
func SystemdLines(p Privileges, groupExists func(name string) bool) []string {
	caps := ""
	if p.Smart {
		caps = strings.Join(smartCaps, " ")
	}
	lines := []string{"CapabilityBoundingSet=" + caps, "AmbientCapabilities=" + caps}
	var groups []string
	if p.Docker && groupExists("docker") {
		groups = append(groups, "docker")
	}
	if p.Smart && groupExists("disk") {
		groups = append(groups, "disk")
	}
	if len(groups) > 0 {
		lines = append(lines, "SupplementaryGroups="+strings.Join(groups, " "))
	}
	return lines
}

// GroupExists reports whether a system group exists.
func GroupExists(name string) bool {
	_, err := user.LookupGroup(name)
	return err == nil
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "yes", "true", "on":
		return true
	}
	return false
}

// CheckSystemdUnit inspects a rendered unit file against the chosen
// privileges. It reports hardening directives that would silently break an
// opted-in collector, and grants that were not opted in. An empty result
// means the unit matches.
func CheckSystemdUnit(unit string, p Privileges) []string {
	values := map[string][]string{}
	for _, line := range strings.Split(unit, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			values[strings.TrimSpace(k)] = append(values[strings.TrimSpace(k)], strings.TrimSpace(v))
		}
	}
	// has reports whether any assignment of key lists word (as a whole word).
	has := func(key, word string) bool {
		for _, v := range values[key] {
			for _, f := range strings.Fields(strings.TrimPrefix(v, "~")) {
				if f == word {
					return true
				}
			}
		}
		return false
	}
	anyOf := func(key string, pred func(string) bool) bool {
		for _, v := range values[key] {
			if pred(v) {
				return true
			}
		}
		return false
	}
	denyList := func(v string) bool { return strings.HasPrefix(v, "~") }
	// allows reports whether an allow/deny-list directive leaves word usable.
	// An absent directive allows everything.
	allows := func(key, word string) bool {
		if len(values[key]) == 0 {
			return true
		}
		if anyOf(key, denyList) {
			return !has(key, word)
		}
		return has(key, word)
	}

	var problems []string
	if p.Smart {
		missing := false
		for _, c := range smartCaps {
			if !has("AmbientCapabilities", c) {
				missing = true
			}
		}
		if missing {
			problems = append(problems, "AmbientCapabilities must include CAP_SYS_RAWIO and CAP_SYS_ADMIN (--enable-smart)")
		}
		if !allows("CapabilityBoundingSet", smartCaps[0]) || !allows("CapabilityBoundingSet", smartCaps[1]) {
			problems = append(problems, "CapabilityBoundingSet must include CAP_SYS_RAWIO and CAP_SYS_ADMIN (--enable-smart)")
		}
		if anyOf("PrivateDevices", truthy) {
			problems = append(problems, "PrivateDevices hides the disks smartctl has to open")
		}
		strict := anyOf("DevicePolicy", func(v string) bool { return v == "closed" || v == "strict" })
		if strict && !anyOf("DeviceAllow", func(v string) bool { return strings.HasPrefix(v, "block-") }) {
			problems = append(problems, "DevicePolicy closes block devices; add DeviceAllow for the disks or drop it")
		}
	} else {
		if has("AmbientCapabilities", smartCaps[0]) || has("AmbientCapabilities", smartCaps[1]) ||
			(!anyOf("CapabilityBoundingSet", denyList) &&
				(has("CapabilityBoundingSet", smartCaps[0]) || has("CapabilityBoundingSet", smartCaps[1]))) {
			problems = append(problems, "the unit grants SMART capabilities without --enable-smart")
		}
		if has("SupplementaryGroups", "disk") {
			problems = append(problems, "the unit grants the disk group without --enable-smart")
		}
	}
	if p.Docker {
		if !allows("RestrictAddressFamilies", "AF_UNIX") {
			problems = append(problems, "RestrictAddressFamilies must include AF_UNIX (container runtime socket)")
		}
	} else if has("SupplementaryGroups", "docker") {
		problems = append(problems, "the unit grants the docker group without --enable-docker")
	}
	if (p.Smart || p.Docker) && anyOf("PrivateUsers", truthy) {
		problems = append(problems, "PrivateUsers removes the capabilities and groups the agent was granted")
	}
	return problems
}
