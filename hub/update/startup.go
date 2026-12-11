package update

import (
	"log/slog"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// SelfUpdate is the part of internal/selfupdate that Settle needs.
type SelfUpdate struct {
	Pending  func() bool
	Confirm  func() error
	Rollback func() error
}

// Settle finishes a pending self-update of the hub. Call it exactly once:
// with nil when the HTTP listener is up, or with the error that stopped the
// hub from starting. It returns the exit code the process must exit with,
// or 0 when the process should carry on.
func Settle(u SelfUpdate, startErr error, log *slog.Logger) int {
	if !u.Pending() {
		return 0
	}
	if startErr == nil {
		if err := u.Confirm(); err != nil {
			log.Warn("could not remove the previous binary after a successful update", "error", err)
		} else {
			log.Info("self-update confirmed")
		}
		return 0
	}
	if err := u.Rollback(); err != nil {
		log.Error("the updated hub failed to start and the previous binary could not be restored", "start_error", startErr, "error", err)
		return 1
	}
	log.Error("the updated hub failed to start; the previous binary was restored", "start_error", startErr)
	return selfupdate.ExitRolledBack
}
