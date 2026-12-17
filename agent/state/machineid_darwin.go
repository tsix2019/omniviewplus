//go:build darwin

package state

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/tsix2019/omniviewplus/internal/childenv"
)

func machineID() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice")
	cmd.Env = childenv.Scrub(os.Environ()) // no OVP_* tokens for the child
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return parseIOPlatformUUID(string(out))
}
