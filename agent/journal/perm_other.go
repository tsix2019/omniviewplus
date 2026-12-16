//go:build !linux

package journal

// CanReadSystemJournal is false where there is no systemd journal.
func CanReadSystemJournal() bool { return false }
