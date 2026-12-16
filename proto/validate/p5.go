package validate

import "regexp"

// LogSourceJournal is the LogRequest.Source value for the systemd journal.
// LogSourceContainer is defined in p2.go.
const LogSourceJournal = "journal"

// unitNameRe is the systemd unit name alphabet (ASCII letters, digits and
// ":-_.\@"), at most 255 bytes. A leading "-" is rejected so a unit name can
// never be taken for a command-line option, and glob characters are not in
// the alphabet, so journalctl treats the value as one literal unit.
var unitNameRe = regexp.MustCompile(`^[a-zA-Z0-9_@:.\\][a-zA-Z0-9_@:.\\-]{0,254}$`)

// journalPriorities are the syslog level names accepted by "journalctl -p",
// indexed by their numeric value.
var journalPriorities = [...]string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}

// UnitName reports whether s is a syntactically valid systemd unit name.
func UnitName(s string) bool { return unitNameRe.MatchString(s) }

// JournalPriorities returns the level names from most to least important.
func JournalPriorities() []string {
	out := make([]string, len(journalPriorities))
	copy(out, journalPriorities[:])
	return out
}

// JournalPriority reports whether s is one of the eight level names.
func JournalPriority(s string) bool {
	for _, p := range journalPriorities {
		if p == s {
			return true
		}
	}
	return false
}

// JournalPriorityName maps a numeric syslog level (0-7) to its name. It
// returns "" for any other number.
func JournalPriorityName(n int) string {
	if n < 0 || n >= len(journalPriorities) {
		return ""
	}
	return journalPriorities[n]
}
