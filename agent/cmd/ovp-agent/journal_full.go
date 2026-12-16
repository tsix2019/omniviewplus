//go:build linux && !ovp_lite

package main

import (
	"github.com/tsix2019/omniviewplus/agent/deep"
	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/agent/journal"
)

// journalBackend returns the systemd journal reader. Its CanRead check makes
// a request fail with journal.ErrNoAccess and the fix for this kind of
// install (grantHint) instead of returning the empty journal an
// unprivileged journalctl shows.
func journalBackend() deep.JournalBackend {
	return &journal.Reader{Runner: execx.DefaultStreamer(), CanRead: journal.CanReadSystemJournal, Hint: journalHint}
}

// journalHint is asked only when the journal is not readable. The journal
// grant needs no configuration value, so no Config is passed.
func journalHint() string { return grantHint("journal", nil) }
