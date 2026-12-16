package execxtest

import (
	"context"
	"io"
	"strings"
	"sync"

	"github.com/tsix2019/omniviewplus/agent/execx"
)

var _ execx.Streamer = (*FakeStreamer)(nil)

// FakeStreamer is a scripted execx.Streamer. Open, when set, supplies the
// output of each started command; otherwise the output is empty.
type FakeStreamer struct {
	Missing bool
	Open    func(name string, args []string) (io.ReadCloser, error)

	mu    sync.Mutex
	calls [][]string
}

func (f *FakeStreamer) Look(string) bool { return !f.Missing }

func (f *FakeStreamer) Start(_ context.Context, name string, args ...string) (io.ReadCloser, error) {
	if f.Missing {
		return nil, execx.ErrNotFound
	}
	f.mu.Lock()
	f.calls = append(f.calls, append([]string{name}, args...))
	f.mu.Unlock()
	if f.Open == nil {
		return io.NopCloser(strings.NewReader("")), nil
	}
	return f.Open(name, args)
}

// Calls returns the command lines started so far (name followed by its
// arguments).
func (f *FakeStreamer) Calls() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = append([]string(nil), c...)
	}
	return out
}
