//go:build !windows

package execx

import (
	"os/exec"
	"syscall"
)

// setupTree makes the child the leader of its own process group and turns
// cancellation into a SIGKILL of the whole group, so grandchildren do not
// outlive a timed-out command. The returned functions run right after Start
// and when the command is finished.
func setupTree(cmd *exec.Cmd) (afterStart func(), cleanup func()) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	return func() {}, func() {}
}
