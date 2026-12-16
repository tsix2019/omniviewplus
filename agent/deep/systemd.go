package deep

import (
	"os/user"
	"sort"
	"strings"
)

// Privileges are the opt-in grants chosen at install time
// (`ovp-agent install --enable-docker` / `--enable-smart` /
// `--enable-journal`). Docker and Smart make the agent's service user
// root-equivalent; Journal lets it read every system log, which may hold
// secrets. All are off by default and the unit then keeps phase 1's
// hardening: no groups, no capabilities.
type Privileges struct {
	Docker  bool // SupplementaryGroups=docker (container runtime socket)
	Smart   bool // SupplementaryGroups=disk plus CAP_SYS_RAWIO and CAP_SYS_ADMIN (NVMe)
	Journal bool // SupplementaryGroups=systemd-journal (read the system journal; P5-a)
}

// journalGroup is the group whose members may read the system journal.
const journalGroup = "systemd-journal"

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
	if p.Journal && groupExists(journalGroup) {
		groups = append(groups, journalGroup)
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

// itemSet is the effective value of a list directive such as
// CapabilityBoundingSet=: with all set it means "everything except items",
// otherwise "exactly items".
type itemSet struct {
	all   bool
	items map[string]bool
}

// effective folds every assignment of a list directive the way systemd does:
// the first non-empty assignment sets the value (a list prefixed with "~"
// means "everything except"), later plain lists add to it, later "~" lists
// remove from it, an empty assignment resets to the empty set and a bare
// "~" resets to the full set. unset is the value when the directive never
// appears.
func effective(assignments []string, unset itemSet, upper bool) itemSet {
	s, isSet := unset, false
	for _, v := range assignments {
		v = strings.TrimSpace(v)
		if v == "" {
			s, isSet = itemSet{items: map[string]bool{}}, true
			continue
		}
		if v == "~" {
			s, isSet = itemSet{all: true, items: map[string]bool{}}, true
			continue
		}
		deny := strings.HasPrefix(v, "~")
		if !isSet {
			s, isSet = itemSet{all: deny, items: map[string]bool{}}, true
		}
		for _, f := range strings.Fields(strings.TrimPrefix(v, "~")) {
			if upper {
				f = strings.ToUpper(f)
			}
			// With all set, items are the exclusions; otherwise the inclusions.
			if deny == s.all {
				s.items[f] = true
			} else {
				delete(s.items, f)
			}
		}
	}
	return s
}

func (s itemSet) has(item string) bool { return s.all != s.items[item] }

// equals reports whether s is exactly the finite set want.
func (s itemSet) equals(want []string) bool {
	if s.all || len(s.items) != len(want) {
		return false
	}
	for _, w := range want {
		if !s.items[w] {
			return false
		}
	}
	return true
}

func (s itemSet) String() string {
	var names []string
	for k := range s.items {
		names = append(names, k)
	}
	sort.Strings(names)
	list := strings.Join(names, " ")
	if s.all {
		return "all except [" + list + "]"
	}
	return "[" + list + "]"
}

// CheckSystemdUnit inspects a rendered unit file against the chosen
// privileges, evaluating list directives the way systemd does (empty
// assignment resets, plain values add, "~" denies). It reports:
//   - a missing CapabilityBoundingSet= line (systemd then keeps the full set);
//   - an effective CapabilityBoundingSet or AmbientCapabilities that is not
//     exactly the expected set: empty, or CAP_SYS_RAWIO and CAP_SYS_ADMIN
//     with --enable-smart;
//   - SupplementaryGroups outside the opted-in groups that exist (docker
//     with --enable-docker, disk with --enable-smart, systemd-journal with
//     --enable-journal);
//   - with --enable-smart: PrivateDevices, and a closed or strict
//     DevicePolicy without a block-device DeviceAllow;
//   - with --enable-docker: RestrictAddressFamilies that excludes AF_UNIX;
//   - with any of the options: PrivateUsers.
//
// An empty result means the unit matches. groupExists is passed in so
// callers stay hermetic; nil means GroupExists.
func CheckSystemdUnit(unit string, p Privileges, groupExists func(name string) bool) []string {
	if groupExists == nil {
		groupExists = GroupExists
	}
	values := map[string][]string{}
	for _, line := range strings.Split(unit, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			k = strings.TrimSpace(k)
			values[k] = append(values[k], strings.TrimSpace(v))
		}
	}
	anyOf := func(key string, pred func(string) bool) bool {
		for _, v := range values[key] {
			if pred(v) {
				return true
			}
		}
		return false
	}

	var problems []string
	wantCaps := []string{}
	if p.Smart {
		wantCaps = smartCaps
	}
	want := "empty"
	if p.Smart {
		want = strings.Join(smartCaps, " ") + " (--enable-smart)"
	}
	if len(values["CapabilityBoundingSet"]) == 0 {
		problems = append(problems, "CapabilityBoundingSet is missing, which keeps every capability; it must be "+want)
	} else if b := effective(values["CapabilityBoundingSet"], itemSet{all: true}, true); !b.equals(wantCaps) {
		problems = append(problems, "CapabilityBoundingSet is "+b.String()+"; it must be "+want)
	}
	if a := effective(values["AmbientCapabilities"], itemSet{}, true); !a.equals(wantCaps) {
		problems = append(problems, "AmbientCapabilities is "+a.String()+"; it must be "+want)
	}

	allowed := map[string]bool{}
	if p.Docker && groupExists("docker") {
		allowed["docker"] = true
	}
	if p.Smart && groupExists("disk") {
		allowed["disk"] = true
	}
	if p.Journal && groupExists(journalGroup) {
		allowed[journalGroup] = true
	}
	groups := effective(values["SupplementaryGroups"], itemSet{}, false)
	var extra []string
	for g := range groups.items {
		if !allowed[g] {
			extra = append(extra, g)
		}
	}
	if groups.all {
		// Not a value systemd accepts for groups; never treat it as harmless.
		problems = append(problems, "SupplementaryGroups is a deny list, which systemd does not support for groups")
	} else if len(extra) > 0 {
		sort.Strings(extra)
		problems = append(problems, "SupplementaryGroups grants groups that were not opted in or do not exist: "+strings.Join(extra, " "))
	}

	if p.Smart {
		if anyOf("PrivateDevices", truthy) {
			problems = append(problems, "PrivateDevices hides the disks smartctl has to open")
		}
		strict := anyOf("DevicePolicy", func(v string) bool { return v == "closed" || v == "strict" })
		if strict && !anyOf("DeviceAllow", func(v string) bool { return strings.HasPrefix(v, "block-") }) {
			problems = append(problems, "DevicePolicy closes block devices; add DeviceAllow for the disks or drop it")
		}
	}
	if p.Docker {
		families := effective(values["RestrictAddressFamilies"], itemSet{all: true}, true)
		if !families.has("AF_UNIX") {
			problems = append(problems, "RestrictAddressFamilies must include AF_UNIX (container runtime socket)")
		}
	}
	if (p.Smart || p.Docker || p.Journal) && anyOf("PrivateUsers", truthy) {
		problems = append(problems, "PrivateUsers removes the capabilities and groups the agent was granted")
	}
	return problems
}
