package update

import (
	"log/slog"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// SelfUpdate is the part of internal/selfupdate that Settle needs, plus the
// optional hooks for data the new binary migrated before it was confirmed.
type SelfUpdate struct {
	Pending  func() bool
	Confirm  func() error
	Rollback func() error

	// RestoreData, if set, runs before Rollback when the updated hub failed
	// to start: it puts back the data the old binary can read (the hub's
	// pre-update database snapshot). When it fails, the binary is not
	// rolled back either, so the new binary and its migrated data stay
	// together and the next start tries again.
	RestoreData func() error
	// DiscardData, if set, runs once the listener is up: from then on the
	// new binary has served, and its writes are kept.
	DiscardData func()
}

// Settle finishes a pending self-update of the hub. Call it exactly once:
// with nil when the HTTP listener is up, or with the error that stopped the
// hub from starting. It returns the exit code the process must exit with,
// or 0 when the process should carry on.
//
// Do not call it when the start failed because the hub was told to stop
// (a SIGTERM or Ctrl-C during startup): that says nothing about the new
// binary, so the update is left pending and the next start settles it.
func Settle(u SelfUpdate, startErr error, log *slog.Logger) int {
	if !u.Pending() {
		return 0
	}
	if startErr == nil {
		if err := u.Confirm(); err != nil {
			if u.DiscardData != nil {
				// The snapshot is discarded below all the same: the new
				// binary has served, and restoring days-old data later
				// would silently lose everything written since.
				log.Error("could not remove the previous binary after a successful update; it remains as .bak, so a later failed start will roll back to it, and the database will not be restorable: the pre-update snapshot is discarded now, and the previous binary cannot open a database this version migrated. Delete the .bak file next to ovp-hub to keep this version", "error", err)
			} else {
				log.Warn("could not remove the previous binary after a successful update; it remains as .bak, so a later failed start will roll back to it", "error", err)
			}
		} else {
			log.Info("self-update confirmed")
		}
		if u.DiscardData != nil {
			u.DiscardData()
		}
		return 0
	}
	if u.RestoreData != nil {
		if err := u.RestoreData(); err != nil {
			log.Error("the updated hub failed to start and its pre-update database snapshot could not be restored; the update is kept in place", "start_error", startErr, "error", err)
			return 1
		}
	}
	if err := u.Rollback(); err != nil {
		log.Error("the updated hub failed to start and the previous binary could not be restored", "start_error", startErr, "error", err)
		return 1
	}
	log.Error("the updated hub failed to start; the previous binary was restored", "start_error", startErr)
	return selfupdate.ExitRolledBack
}
