package execx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as a helper process: when EXECX_HELPER is set the test
// binary behaves like a small external command instead of running tests.
func TestMain(m *testing.M) {
	switch os.Getenv("EXECX_HELPER") {
	case "":
		os.Exit(m.Run())
	case "echo":
		fmt.Print(strings.Join(os.Args[1:], "|"))
		os.Exit(0)
	case "exit3":
		fmt.Print("partial")
		os.Exit(3)
	case "flood":
		chunk := strings.Repeat("x", 64<<10)
		for i := 0; i < 80; i++ { // 5 MiB
			fmt.Print(chunk)
		}
		os.Exit(0)
	case "hang":
		fmt.Println("tick")
		os.Stdout.Sync()
		time.Sleep(time.Hour) // helper process only; the test kills it
	case "ovpenv":
		fmt.Print(os.Getenv("OVP_TOKEN") + "|" + os.Getenv("OVP_ENROLL_TOKEN") + "|" + os.Getenv("KEEP_ME"))
		os.Exit(0)
	case "locale":
		fmt.Print(os.Getenv("LC_ALL"))
		os.Exit(0)
	}
}

func self() string { return os.Args[0] }

func TestRunPassesArgsVerbatim(t *testing.T) {
	t.Setenv("EXECX_HELPER", "echo")
	res, err := OS{}.Run(context.Background(), self(), "a b", "$HOME;rm -rf /", "--x=1")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Stdout); got != "a b|$HOME;rm -rf /|--x=1" {
		t.Fatalf("args were altered: %q", got)
	}
	if res.ExitCode != 0 || res.Truncated {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRunNonZeroExitIsNotAnError(t *testing.T) {
	t.Setenv("EXECX_HELPER", "exit3")
	res, err := OS{}.Run(context.Background(), self())
	if err != nil {
		t.Fatalf("non-zero exit must not be an error: %v", err)
	}
	if res.ExitCode != 3 || string(res.Stdout) != "partial" {
		t.Fatalf("unexpected result: code=%d out=%q", res.ExitCode, res.Stdout)
	}
}

func TestRunMissingCommand(t *testing.T) {
	r := OS{}
	if r.Look("ovp-definitely-missing-command") {
		t.Fatal("Look reported a missing command as present")
	}
	_, err := r.Run(context.Background(), "ovp-definitely-missing-command", "x")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if !r.Look(self()) {
		t.Fatal("Look must accept an absolute path to an executable")
	}
}

func TestRunCapsOutput(t *testing.T) {
	t.Setenv("EXECX_HELPER", "flood")
	res, err := OS{MaxOutput: 1 << 20}.Run(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stdout) != 1<<20 || !res.Truncated {
		t.Fatalf("len=%d truncated=%v, want 1MiB and truncated", len(res.Stdout), res.Truncated)
	}
}

func TestRunTimesOut(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	_, err := OS{Timeout: 300 * time.Millisecond}.Run(context.Background(), self())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestSampleReturnsPartialOutput(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	res, err := OS{}.Sample(context.Background(), 500*time.Millisecond, self())
	if err != nil {
		t.Fatalf("Sample must not fail when it kills the command: %v", err)
	}
	if !strings.HasPrefix(string(res.Stdout), "tick") || res.ExitCode != -1 {
		t.Fatalf("unexpected result: code=%d out=%q", res.ExitCode, res.Stdout)
	}
}

func TestRunForcesCLocale(t *testing.T) {
	t.Setenv("EXECX_HELPER", "locale")
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	res, err := OS{}.Run(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "C" {
		t.Fatalf("LC_ALL = %q, want C", res.Stdout)
	}
}

// The agent's own credentials must never reach a helper command.
func TestRunScrubsOVPEnvironment(t *testing.T) {
	t.Setenv("EXECX_HELPER", "ovpenv")
	t.Setenv("OVP_TOKEN", "secret-token")
	t.Setenv("OVP_ENROLL_TOKEN", "secret-enroll")
	t.Setenv("KEEP_ME", "yes")
	res, err := OS{}.Run(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Stdout); got != "||yes" {
		t.Fatalf("child saw %q, want OVP_* removed and other variables kept", got)
	}
}
