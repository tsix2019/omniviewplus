package journal

// journalGroups are the groups whose members may read the system journal
// (journalctl(1): systemd-journal, adm and wheel).
var journalGroups = []string{"systemd-journal", "adm", "wheel"}

// canRead reports whether a process with the given effective user and group
// ids may read the system journal. lookup maps a group name to its id.
func canRead(euid int, gids []int, lookup func(name string) (int, bool)) bool {
	if euid == 0 {
		return true
	}
	for _, name := range journalGroups {
		want, ok := lookup(name)
		if !ok {
			continue
		}
		for _, g := range gids {
			if g == want {
				return true
			}
		}
	}
	return false
}
