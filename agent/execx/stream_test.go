package execx

import (
	"bufio"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var _ Streamer = OS{}

func TestStartPassesArgsVerbatimAndStreams(t *testing.T) {
	t.Setenv("EXECX_HELPER", "echo")
	rc, err := OS{}.Start(context.Background(), self(), "a b", "$HOME;rm -rf /", "-u")
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "a b|$HOME;rm -rf /|-u" {
		t.Fatalf("args were altered: %q", out)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := rc.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestStartMissingCommand(t *testing.T) {
	_, err := OS{}.Start(context.Background(), "ovp-definitely-missing-command")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// done runs f and fails the test when it does not return in time.
func done(t *testing.T, what string, f func()) {
	t.Helper()
	ch := make(chan struct{})
	go func() { f(); close(ch) }()
	select {
	case <-ch:
	case <-time.After(15 * time.Second):
		t.Fatalf("%s did not finish", what)
	}
}

func TestStartCloseKillsTheProcess(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	rc, err := OS{}.Start(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(rc)
	line, err := br.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "tick" {
		t.Fatalf("first line = %q, err = %v", line, err)
	}
	done(t, "Close", func() { rc.Close() })
	if _, err := br.ReadByte(); err == nil {
		t.Fatal("reading after Close must fail")
	}
}

func TestStartContextCancelEndsTheStream(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	ctx, cancel := context.WithCancel(context.Background())
	rc, err := OS{}.Start(ctx, self())
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	br := bufio.NewReader(rc)
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	cancel()
	done(t, "read after cancel", func() { io.Copy(io.Discard, br) })
}

// A Close that races a blocked Read must unblock it (the race detector
// checks the two do not conflict).
func TestStartCloseUnblocksConcurrentRead(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	rc, err := OS{}.Start(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(rc)
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	readDone := make(chan struct{})
	go func() { io.Copy(io.Discard, br); close(readDone) }()
	done(t, "concurrent Close", func() { rc.Close(); rc.Close() })
	done(t, "blocked Read", func() { <-readDone })
}

// The agent's own credentials must never reach a streamed command
// (journalctl and the like), and the C locale is forced as for Run.
func TestStartScrubsOVPEnvironment(t *testing.T) {
	t.Setenv("EXECX_HELPER", "ovpenv")
	t.Setenv("OVP_TOKEN", "secret-token")
	t.Setenv("OVP_ENROLL_TOKEN", "secret-enroll")
	t.Setenv("KEEP_ME", "yes")
	rc, err := OS{}.Start(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	out, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(out); got != "||yes" {
		t.Fatalf("child saw %q, want OVP_* removed and other variables kept", got)
	}
}

func TestStartForcesCLocale(t *testing.T) {
	t.Setenv("EXECX_HELPER", "locale")
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	rc, err := OS{}.Start(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	out, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "C" {
		t.Fatalf("LC_ALL = %q, want C", out)
	}
}

// Ending a stream, by Close or by cancelling its context, must not leave
// grandchildren running (Unix: process group SIGKILL; Windows: Job object).
func TestStartEndKillsGrandchildren(t *testing.T) {
	for _, how := range []string{"close", "cancel"} {
		t.Run(how, func(t *testing.T) {
			beatFile := filepath.Join(t.TempDir(), "beat")
			t.Setenv("EXECX_HELPER", "spawner")
			t.Setenv("EXECX_BEAT", beatFile)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rc, err := OS{}.Start(ctx, self())
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			// Drain the output like a real consumer does. On Windows the
			// pipe is synchronous: an unread write in the child would also
			// stall the grandchild, which shares the handle.
			go io.Copy(io.Discard, rc)
			deadline := time.Now().Add(30 * time.Second)
			for beat(beatFile) == "" {
				if time.Now().After(deadline) {
					t.Fatal("grandchild never started")
				}
				<-time.After(10 * time.Millisecond)
			}
			if how == "close" {
				done(t, "Close", func() { rc.Close() })
			} else {
				cancel()
			}

			// The heartbeat must stop: the value stays the same for 500 ms.
			stop := time.Now().Add(30 * time.Second)
			last, since := beat(beatFile), time.Now()
			for time.Since(since) < 500*time.Millisecond {
				if time.Now().After(stop) {
					t.Fatal("grandchild is still running after the stream ended")
				}
				if cur := beat(beatFile); cur != last {
					last, since = cur, time.Now()
				}
				<-time.After(10 * time.Millisecond)
			}
		})
	}
}

// A command that fails on its own must not end like an empty stream: after
// its output, Read reports the exit status (and only that, not its standard
// error), again on every later Read, and Close still works.
func TestStartReportsNonZeroExit(t *testing.T) {
	t.Setenv("EXECX_HELPER", "exit3")
	rc, err := OS{}.Start(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(rc)
	if string(out) != "partial" {
		t.Fatalf("output = %q, want the output before the exit", out)
	}
	if err == nil || err.Error() != self()+": exit status 3" {
		t.Fatalf("err = %v, want the exit status", err)
	}
	if _, again := rc.Read(make([]byte, 8)); again == nil || again.Error() != err.Error() {
		t.Fatalf("second Read: %v, want %v", again, err)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
}

// Status 0 ends with plain io.EOF, also on a Read after the end.
func TestStartCleanExitIsEOF(t *testing.T) {
	t.Setenv("EXECX_HELPER", "echo")
	rc, err := OS{}.Start(context.Background(), self(), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	buf := make([]byte, 64)
	for err == nil {
		_, err = rc.Read(buf)
	}
	if err != io.EOF {
		t.Fatalf("err = %v, want io.EOF", err)
	}
	if _, err := rc.Read(buf); err != io.EOF {
		t.Fatalf("Read after the end: %v, want io.EOF", err)
	}
}

// A process killed by Close or by cancelling its context is not a failure:
// its stream ends with io.EOF, never with the status of the kill.
func TestStartKilledStreamEndsWithEOF(t *testing.T) {
	for _, how := range []string{"close", "cancel"} {
		t.Run(how, func(t *testing.T) {
			t.Setenv("EXECX_HELPER", "hang")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rc, err := OS{}.Start(ctx, self())
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			br := bufio.NewReader(rc)
			if _, err := br.ReadString('\n'); err != nil {
				t.Fatal(err)
			}
			end := make(chan error, 1)
			go func() { _, err := io.Copy(io.Discard, br); end <- err }()
			if how == "close" {
				rc.Close()
			} else {
				cancel()
			}
			var got error
			done(t, "Read after "+how, func() { got = <-end })
			if got != nil { // io.Copy reports io.EOF as nil
				t.Fatalf("stream ended with %v, want io.EOF", got)
			}
		})
	}
}
