// Package execx runs external helper commands for collectors. Commands are
// started directly (never through a shell) with fixed arguments, a timeout
// and an output cap.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	DefaultTimeout   = 20 * time.Second
	DefaultMaxOutput = 4 << 20
)

// ErrNotFound is returned when the command does not exist. Collectors treat
// it as "unsupported until restart".
var ErrNotFound = errors.New("execx: command not found")

// Result is the outcome of a finished (or killed) command.
type Result struct {
	Stdout    []byte
	ExitCode  int  // -1 when the process was killed by Sample
	Truncated bool // output exceeded the cap and was cut
}

// Runner abstracts command execution so collectors can be tested with
// recorded outputs.
type Runner interface {
	// Look reports whether the command exists.
	Look(name string) bool
	// Run executes the command. A non-zero exit code is not an error.
	Run(ctx context.Context, name string, args ...string) (Result, error)
	// Sample runs a command that does not exit on its own for at most d,
	// kills it and returns the output captured so far.
	Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error)
}

// OS runs real processes. The zero value uses the default limits.
type OS struct {
	Timeout   time.Duration
	MaxOutput int
}

// Default returns the Runner used in production.
func Default() Runner { return OS{} }

func (o OS) Look(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func (o OS) Run(ctx context.Context, name string, args ...string) (Result, error) {
	limit := o.Timeout
	if limit <= 0 {
		limit = DefaultTimeout
	}
	return o.run(ctx, limit, false, name, args)
}

func (o OS) Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error) {
	limit := o.Timeout
	if limit <= 0 {
		limit = DefaultTimeout
	}
	if d > limit {
		d = limit
	}
	return o.run(ctx, d, true, name, args)
}

func (o OS) run(parent context.Context, limit time.Duration, killOK bool, name string, args []string) (Result, error) {
	path, err := lookPath(name)
	if err != nil {
		return Result{}, err
	}
	max := o.MaxOutput
	if max <= 0 {
		max = DefaultMaxOutput
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()

	out := &capWriter{max: max}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = childEnv(os.Environ())
	cmd.Stdout = out
	cmd.WaitDelay = 2 * time.Second
	afterStart, cleanup := setupTree(cmd)
	defer cleanup()
	runErr := cmd.Start()
	if runErr == nil {
		afterStart()
		runErr = cmd.Wait()
	}

	res := Result{Stdout: out.buf.Bytes(), Truncated: out.truncated}
	if runErr == nil {
		return res, nil
	}
	if ctx.Err() != nil {
		if killOK && parent.Err() == nil {
			res.ExitCode = -1
			return res, nil
		}
		return res, fmt.Errorf("execx: %s: %w", name, ctx.Err())
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, fmt.Errorf("execx: %s: %w", name, runErr)
}

// lookPath resolves name like exec.LookPath. Only a genuinely missing command
// becomes ErrNotFound, which collectors cache as "unsupported"; ErrDot,
// permission errors and the like are returned as they are.
func lookPath(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("execx: %s: %w", name, err)
	}
	return path, nil
}

// childEnv copies env without the agent's own OVP_* settings (tokens, enroll
// tokens) and forces the C locale, because parsers rely on untranslated output.
func childEnv(env []string) []string {
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		if len(kv) >= 4 && strings.EqualFold(kv[:4], "OVP_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "LC_ALL=C", "LANG=C")
}

// capWriter keeps at most max bytes and silently discards the rest so the
// child never blocks on a full pipe.
type capWriter struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	room := w.max - w.buf.Len()
	if room <= 0 {
		w.truncated = w.truncated || len(p) > 0
		return len(p), nil
	}
	if len(p) > room {
		w.buf.Write(p[:room])
		w.truncated = true
		return len(p), nil
	}
	w.buf.Write(p)
	return len(p), nil
}
