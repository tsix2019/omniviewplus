//go:build unix

package nas

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ownProcessGroup starts cmd in its own process group and makes the context
// cancellation kill the whole group, so that processes a script started in
// the background do not outlive a timed-out test.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// TestRunFileTimeout checks that a script that does not return fails with a
// "timed out" error and that what it started in the background is killed.
func TestRunFileTimeout(t *testing.T) {
	needShell(t, "sleep")
	old := scriptTimeout
	scriptTimeout = time.Second
	t.Cleanup(func() { scriptTimeout = old })

	dir := t.TempDir()
	script := filepath.Join(dir, "hang.sh")
	pidFile := filepath.Join(dir, "pid")
	writeExecutable(t, script, "sleep 300 &\necho $! >\"$1\"\nwait\n")
	start := time.Now()
	_, err := runFile(t, nil, script, pidFile)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("runFile returned after %v", d)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	// Gone, or a zombie waiting for a parent that does not reap (PID 1 in a
	// container may not).
	deadline := time.Now().Add(5 * time.Second)
	for {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil || strings.Contains(string(stat), ") Z ") {
			break
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the background process %d survived the timeout", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
