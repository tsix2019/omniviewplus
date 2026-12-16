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
	// cancelling ctx does the same. Standard error is discarded. Once the
	// output is drained, Read reports io.EOF if the command exited with
	// status 0, or an error naming its exit status otherwise (never its
	// standard error); after Close or cancel it reports io.EOF.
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
	p := &procStream{name: name, out: out, cmd: cmd, ctx: ctx, cancel: cancel, cleanup: cleanup}
	// Cancelling ctx kills the tree (cmd.Cancel); also reap the process and
	// release the tree handle even if the caller never calls Close.
	context.AfterFunc(ctx, func() { p.Close() })
	return p, nil
}

// procStream is the standard output of a running process.
type procStream struct {
	name    string
	out     io.ReadCloser
	cmd     *exec.Cmd
	ctx     context.Context
	cancel  context.CancelFunc
	cleanup func()
	once    sync.Once
	err     error // the end of the stream, set by end
}

// Read reads the command's output. At the end of the output it reaps the
// command and reports io.EOF, or an error with the exit status when the
// command failed on its own. Once the stream has been closed (or its context
// cancelled) it reports io.EOF rather than a closed-file error or the
// status of the killed process, whichever happened to end the read first.
func (p *procStream) Read(b []byte) (int, error) {
	n, err := p.out.Read(b)
	if err == io.EOF || errors.Is(err, os.ErrClosed) {
		err = p.end()
	}
	return n, err
}

// end reaps the process, once, and returns how the stream ended. Read calls
// it when the output is drained (Wait may close the pipe then); Close
// cancels first, which kills the process tree.
func (p *procStream) end() error {
	p.once.Do(func() {
		p.err = io.EOF
		// An *exec.ExitError reads "exit status 1" or "signal: killed".
		if err := p.cmd.Wait(); err != nil && p.ctx.Err() == nil {
			p.err = errors.New(p.name + ": " + err.Error())
		}
		p.cancel()
		p.cleanup()
	})
	return p.err
}

// Close kills the process tree (if it is still running) and waits for it,
// which also closes the pipe and so unblocks a concurrent Read. It may be
// called more than once and always returns nil.
func (p *procStream) Close() error {
	p.cancel()
	p.end()
	return nil
}
