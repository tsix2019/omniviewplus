// Package execxtest provides a scripted execx.Runner for collector tests.
package execxtest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
)

// Fake answers commands with outputs registered through Set.
type Fake struct {
	mu      sync.Mutex
	outputs map[string]execx.Result
	names   map[string]bool
	missing map[string]bool
	calls   []string
}

// New returns an empty Fake: every command is missing until Set is called.
func New() *Fake {
	return &Fake{outputs: map[string]execx.Result{}, names: map[string]bool{}, missing: map[string]bool{}}
}

// Set registers the output for an exact command line ("name arg1 arg2").
func (f *Fake) Set(cmdline string, stdout string, exitCode int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outputs[cmdline] = execx.Result{Stdout: []byte(stdout), ExitCode: exitCode}
	f.names[strings.SplitN(cmdline, " ", 2)[0]] = true
}

// SetMissing makes the command disappear.
func (f *Fake) SetMissing(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.missing[name] = true
}

// Count returns how many executed command lines start with prefix.
func (f *Fake) Count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *Fake) Look(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names[name] && !f.missing[name]
}

func (f *Fake) Run(_ context.Context, name string, args ...string) (execx.Result, error) {
	cmdline := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.names[name] || f.missing[name] {
		return execx.Result{}, execx.ErrNotFound
	}
	f.calls = append(f.calls, cmdline)
	res, ok := f.outputs[cmdline]
	if !ok {
		return execx.Result{}, fmt.Errorf("execxtest: unexpected command: %s", cmdline)
	}
	return res, nil
}

func (f *Fake) Sample(ctx context.Context, _ time.Duration, name string, args ...string) (execx.Result, error) {
	return f.Run(ctx, name, args...)
}
