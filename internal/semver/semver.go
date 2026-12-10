// Package semver compares Semantic Versioning 2.0.0 version strings.
package semver

import "strings"

type version struct {
	major, minor, patch string   // decimal digits without leading zeros
	pre                 []string // dot-separated pre-release identifiers; nil for a release
}

// Valid reports whether s is a semantic version of the form
// MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD]. A single leading "v" is tolerated.
func Valid(s string) bool {
	_, ok := parse(s)
	return ok
}

// Compare returns -1, 0 or 1 depending on whether a is lower than, equal to
// or higher than b. A leading "v" is tolerated, build metadata is ignored and
// a pre-release is lower than its release. An invalid version is lower than
// any valid version; two invalid versions compare equal.
func Compare(a, b string) int {
	va, okA := parse(a)
	vb, okB := parse(b)
	switch {
	case !okA && !okB:
		return 0
	case !okA:
		return -1
	case !okB:
		return 1
	}
	if c := compareNumeric(va.major, vb.major); c != 0 {
		return c
	}
	if c := compareNumeric(va.minor, vb.minor); c != 0 {
		return c
	}
	if c := compareNumeric(va.patch, vb.patch); c != 0 {
		return c
	}
	return comparePre(va.pre, vb.pre)
}

func parse(s string) (version, bool) {
	var v version
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		if !validIdentifiers(s[i+1:], false) {
			return v, false
		}
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		if !validIdentifiers(s[i+1:], true) {
			return v, false
		}
		v.pre = strings.Split(s[i+1:], ".")
		s = s[:i]
	}
	core := strings.Split(s, ".")
	if len(core) != 3 {
		return v, false
	}
	for _, n := range core {
		if !isNumeric(n) || hasLeadingZero(n) {
			return v, false
		}
	}
	v.major, v.minor, v.patch = core[0], core[1], core[2]
	return v, true
}

// validIdentifiers checks a dot-separated list of pre-release or build
// identifiers. Numeric pre-release identifiers must not have leading zeros.
func validIdentifiers(s string, pre bool) bool {
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return false
		}
		for i := 0; i < len(id); i++ {
			c := id[i]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-') {
				return false
			}
		}
		if pre && isNumeric(id) && hasLeadingZero(id) {
			return false
		}
	}
	return true
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func hasLeadingZero(s string) bool {
	return len(s) > 1 && s[0] == '0'
}

// compareNumeric compares two decimal strings without leading zeros, so it
// cannot overflow whatever their length.
func compareNumeric(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

func comparePre(a, b []string) int {
	switch {
	case len(a) == 0 && len(b) == 0:
		return 0
	case len(a) == 0:
		return 1 // a release is higher than any of its pre-releases
	case len(b) == 0:
		return -1
	}
	for i := 0; i < len(a) && i < len(b); i++ {
		if c := compareIdentifier(a[i], b[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	}
	return 0
}

func compareIdentifier(a, b string) int {
	na, nb := isNumeric(a), isNumeric(b)
	switch {
	case na && nb:
		return compareNumeric(a, b)
	case na:
		return -1 // numeric identifiers are lower than alphanumeric ones
	case nb:
		return 1
	}
	return strings.Compare(a, b)
}
