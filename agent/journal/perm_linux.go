//go:build linux

package journal

import (
	"os"
	"os/user"
	"strconv"
)

// CanReadSystemJournal reports whether this process is root or a member of a
// group that may read the system journal. Without that, journalctl silently
// shows only the calling user's own entries.
func CanReadSystemJournal() bool {
	gids, err := os.Getgroups()
	if err != nil {
		gids = nil
	}
	gids = append(gids, os.Getegid())
	return canRead(os.Geteuid(), gids, func(name string) (int, bool) {
		g, err := user.LookupGroup(name)
		if err != nil {
			return 0, false
		}
		id, err := strconv.Atoi(g.Gid)
		return id, err == nil
	})
}
