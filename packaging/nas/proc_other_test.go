//go:build !unix

package nas

import "os/exec"

// ownProcessGroup does nothing here: the script tests run on Linux only
// (needShell), and the default cancellation kills the process.
func ownProcessGroup(*exec.Cmd) {}
