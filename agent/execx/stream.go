package execx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Streamer starts commands whose output is consumed while they run (for
// example "journalctl -f"). Like Runner it never goes through a shell.
type Streamer interface {
	// Look reports whether the command exists.
	Look(name string) bool
	// Start runs the command and returns its standard output. Closing the
	// reader kills the process (and its descendants) and reaps it;
	// cancelling ctx does the same. Standard error is discarded.
	Start(ctx context.Context, name string, args ...string) (io.ReadCloser, error)
}

// DefaultStreamer returns the Streamer used in production.
func DefaultStreamer() Streamer { return OS{} }

// Start runs name with args verbatim, with the same environment as Run (no
// OVP_* variables, C locale) and the same process-tree handling, and returns
// its standard output. Timeout and MaxOutput do not apply: the stream runs
// until it is closed, ctx is cancelled or the command exits.
func (o OS) Start(parent context.Context, name string, args ...string) (io.ReadCloser, error) {
	path, err := lookPath(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = childEnv(os.Environ())
	cmd.WaitDelay = 2 * time.Second
	afterStart, cleanup := setupTree(cmd)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		cleanup()
		return nil, fmt.Errorf("execx: %s: %w", name, err)
	}
	afterStart()
	p := &procStream{out: out, cmd: cmd, cancel: cancel, cleanup: cleanup}
	// Cancelling ctx kills the tree (cmd.Cancel); also reap the process and
	// release the tree handle even if the caller never calls Close.
	context.AfterFunc(ctx, func() { p.Close() })
	return p, nil
}

// procStream is the standard output of a running process.
type procStream struct {
	out     io.ReadCloser
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	cleanup func()
	once    sync.Once
}

// Read reads the command's output. Once the stream has been closed (or its
// context cancelled) it reports io.EOF rather than a closed-file error,
// whichever of the two happened to end the read first.
func (p *procStream) Read(b []byte) (int, error) {
	n, err := p.out.Read(b)
	if err != nil && errors.Is(err, os.ErrClosed) {
		err = io.EOF
	}
	return n, err
}

// Close kills the process tree (if it is still running) and waits for it,
// which also closes the pipe and so unblocks a concurrent Read. It may be
// called more than once and always returns nil.
func (p *procStream) Close() error {
	p.once.Do(func() {
		p.cancel()
		_ = p.cmd.Wait()
		p.cleanup()
	})
	return nil
}
