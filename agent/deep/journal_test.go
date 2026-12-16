package deep

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/tsix2019/omniviewplus/agent/collector"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type fakeJournal struct {
	available bool
	out       string
	status    string // returned by Status when set
	err       error  // returned by Logs when set
	wrap      func(io.Reader) io.Reader

	mu    sync.Mutex
	calls []string // "<unit>/<priority>/<tail>/<follow>"
}

func (f *fakeJournal) Available() bool { return f.available }

func (f *fakeJournal) Logs(_ context.Context, unit, priority string, tail uint32, follow bool) (io.ReadCloser, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf("%s/%s/%d/%t", unit, priority, tail, follow))
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var r io.Reader = strings.NewReader(f.out)
	if f.wrap != nil {
		r = f.wrap(r)
	}
	return io.NopCloser(r), nil
}

func (f *fakeJournal) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// statusJournal adds journal.Reader's Status method.
type statusJournal struct{ *fakeJournal }

func (s statusJournal) Status() string { return s.status }

func journalRequest(id uint64, unit, priority string) *ovpv1.HubMessage {
	return &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: &ovpv1.LogRequest{
		StreamId: id, Source: "journal", Name: unit, Priority: priority, Tail: 20,
	}}}
}

func TestJournalCapability(t *testing.T) {
	s := newChanSink()
	cases := []struct {
		name string
		o    Options
		want []string
	}{
		{"enabled and available", Options{SystemLogs: true, Journal: &fakeJournal{available: true}}, []string{"logs.journal"}},
		{"switched off", Options{SystemLogs: false, Journal: &fakeJournal{available: true}}, []string{}},
		{"journalctl missing or unreadable", Options{SystemLogs: true, Journal: &fakeJournal{}}, []string{}},
		{"not in this build", Options{SystemLogs: true}, []string{}},
	}
	for _, c := range cases {
		c.o.Send, c.o.Clock = s.send, testClock()
		if got := New(c.o).Capabilities(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Capabilities = %#v, want %#v", c.name, got, c.want)
		}
	}
}

// Both sources together: one manager, both capabilities.
func TestJournalAndContainerCapabilities(t *testing.T) {
	containers := &fakeSnap{kind: "containers", supported: true}
	e := New(Options{
		Collectors: []collector.Collector{containers}, Clock: testClock(),
		Logs: newPipeBackend(), ContainerLogs: true,
		Journal: &fakeJournal{available: true}, SystemLogs: true,
	})
	want := []string{"snapshot.containers", "logs.container", "logs.journal"}
	if got := e.Capabilities(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Capabilities = %v, want %v", got, want)
	}
	// The runtime going away drops logs.container only.
	containers.supported = false
	if got := e.Capabilities(); !reflect.DeepEqual(got, []string{"logs.journal"}) {
		t.Fatalf("Capabilities without a runtime = %v", got)
	}
}

func TestJournalRequestIsStreamed(t *testing.T) {
	s := newChanSink()
	j := &fakeJournal{available: true, out: `{"ts":1,"unit":"nginx.service","priority":"err","text":"boom"}` + "\n"}
	e := New(Options{SystemLogs: true, Journal: j, Send: s.send, Clock: testClock()})
	if !e.HandleHub(journalRequest(3, "nginx.service", "err")) {
		t.Fatal("LogRequest must be consumed")
	}
	c := s.next(t)
	if c.GetStreamId() != 3 || string(c.GetData()) != j.out || c.GetEof() {
		t.Fatalf("chunk = %v", c)
	}
	c = s.next(t)
	if !c.GetEof() || c.GetError() != "" {
		t.Fatalf("eof chunk = %v", c)
	}
	if got := j.seen(); !reflect.DeepEqual(got, []string{"nginx.service/err/20/false"}) {
		t.Fatalf("backend calls = %v", got)
	}
}

func TestJournalRequestRefusedWhenOff(t *testing.T) {
	s := newChanSink()
	j := &fakeJournal{available: true}
	e := New(Options{SystemLogs: false, Journal: j, Send: s.send, Clock: testClock()})
	if !e.HandleHub(journalRequest(4, "", "")) {
		t.Fatal("LogRequest must be consumed")
	}
	c := s.next(t)
	if c.GetStreamId() != 4 || !c.GetEof() || c.GetError() != "system logs are disabled" {
		t.Fatalf("chunk = %v", c)
	}
	if len(j.seen()) != 0 {
		t.Fatal("the journal was read although system logs are off")
	}
}

// Switched on but unreadable: the refusal carries the backend's reason, so
// the viewer learns what to change instead of seeing an empty log.
func TestJournalRequestRefusedWithReasonWhenUnreadable(t *testing.T) {
	s := newChanSink()
	j := statusJournal{&fakeJournal{status: "the agent user may not read the system journal (--enable-journal)"}}
	e := New(Options{SystemLogs: true, Journal: j, Send: s.send, Clock: testClock()})
	e.HandleHub(journalRequest(7, "", ""))
	c := s.next(t)
	if !c.GetEof() || c.GetError() != "system logs are unavailable: the agent user may not read the system journal (--enable-journal)" {
		t.Fatalf("chunk = %v", c)
	}
	if len(j.seen()) != 0 {
		t.Fatal("an unreadable journal was started")
	}
	e = New(Options{SystemLogs: true, Send: s.send, Clock: testClock()})
	e.HandleHub(journalRequest(8, "", ""))
	if c := s.next(t); !c.GetEof() || !strings.Contains(c.GetError(), "not available in this build") {
		t.Fatalf("chunk = %v", c)
	}
}

// An error from the backend (journal.ErrNoAccess when the access check fails
// at request time) ends the stream with that text.
func TestJournalBackendErrorIsReported(t *testing.T) {
	s := newChanSink()
	j := &fakeJournal{available: true, err: errors.New("the agent user may not read the system journal")}
	e := New(Options{SystemLogs: true, Journal: j, Send: s.send, Clock: testClock()})
	e.HandleHub(journalRequest(9, "", ""))
	if c := s.next(t); c.GetStreamId() != 9 || !c.GetEof() || c.GetError() != j.err.Error() {
		t.Fatalf("chunk = %v", c)
	}
}

// With only system logs on, a container request gets the container reason.
func TestContainerRequestRefusedWhenOnlyJournalIsOn(t *testing.T) {
	s := newChanSink()
	e := New(Options{SystemLogs: true, Journal: &fakeJournal{available: true}, Send: s.send, Clock: testClock()})
	e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 5, Source: "container", Name: "web"},
	}})
	c := s.next(t)
	if !c.GetEof() || c.GetError() != "container logs are disabled" {
		t.Fatalf("chunk = %v", c)
	}
}

func TestJournalRequestWithBadUnitIsInvalid(t *testing.T) {
	s := newChanSink()
	j := &fakeJournal{available: true}
	e := New(Options{SystemLogs: true, Journal: j, Send: s.send, Clock: testClock()})
	e.HandleHub(journalRequest(6, "-f", ""))
	c := s.next(t)
	if !c.GetEof() || c.GetError() != "invalid request" {
		t.Fatalf("chunk = %v", c)
	}
	if len(j.seen()) != 0 {
		t.Fatal("an invalid unit reached the backend")
	}
}

// Container and journal streams share the limit of four per agent.
func TestJournalSharesTheStreamLimit(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	pr, pw := io.Pipe()
	defer pw.Close()
	m.journal = journalFunc(func() (io.ReadCloser, error) { return pr, nil })
	for i, name := range []string{"a", "b", "c"} {
		m.start(request(uint64(i+1), name))
	}
	m.start(&ovpv1.LogRequest{StreamId: 4, Source: "journal", Follow: true})
	eventually(t, func() bool { return m.active() == 4 })
	m.start(&ovpv1.LogRequest{StreamId: 5, Source: "journal", Follow: true})
	if c := s.next(t); c.GetStreamId() != 5 || c.GetError() != "too many streams" {
		t.Fatalf("chunk = %v", c)
	}
	m.shutdown()
}

type journalFunc func() (io.ReadCloser, error)

func (journalFunc) Available() bool { return true }
func (f journalFunc) Logs(context.Context, string, string, uint32, bool) (io.ReadCloser, error) {
	return f()
}

// Journal chunks end on a line boundary however the reads are cut, carry
// every byte once and stay within logChunkBytes; a line split by the reads
// is held back until its newline arrives.
func TestJournalChunksEndOnLineBoundaries(t *testing.T) {
	var in bytes.Buffer
	for i := 0; in.Len() < 3*logChunkBytes; i++ {
		// Lines of very different lengths, up to about 17 KiB (the largest
		// line agent/journal emits).
		fmt.Fprintf(&in, `{"ts":%d,"unit":"u","priority":"info","text":"%s"}`+"\n", i, strings.Repeat("x", (i*7919)%(17<<10)))
	}
	for name, wrap := range map[string]func(io.Reader) io.Reader{
		"one byte per read": iotest.OneByteReader,
		"odd reads":         func(r io.Reader) io.Reader { return &oddReader{r: r} },
		"whole buffers":     nil,
	} {
		t.Run(name, func(t *testing.T) {
			s := newChanSink()
			m := newTestManager(nil, s, testClock())
			m.journal = &fakeJournal{available: true, out: in.String(), wrap: wrap}
			m.start(&ovpv1.LogRequest{StreamId: 1, Source: "journal", Tail: 10})
			var got []byte
			for {
				c := s.next(t)
				if c.GetEof() {
					if c.GetError() != "" {
						t.Fatalf("eof error %q", c.GetError())
					}
					break
				}
				d := c.GetData()
				if len(d) == 0 || len(d) > logChunkBytes || d[len(d)-1] != '\n' {
					t.Fatalf("chunk of %d bytes does not end a line or is too large", len(d))
				}
				got = append(got, d...)
			}
			if !bytes.Equal(got, in.Bytes()) {
				t.Fatalf("got %d bytes, want %d", len(got), in.Len())
			}
			m.wg.Wait()
		})
	}
}

// A journal line longer than the buffer is still passed on (in pieces), and
// a last line without a newline is flushed at the end of the stream.
func TestJournalChunksPassOversizedAndUnterminatedLines(t *testing.T) {
	long := strings.Repeat("y", logChunkBytes+100) + "\n"
	in := long + "tail without newline"
	s := newChanSink()
	m := newTestManager(nil, s, testClock())
	m.journal = &fakeJournal{available: true, out: in, wrap: iotest.HalfReader}
	m.start(&ovpv1.LogRequest{StreamId: 1, Source: "journal", Tail: 10})
	var got []byte
	for {
		c := s.next(t)
		if c.GetEof() {
			break
		}
		if len(c.GetData()) > logChunkBytes {
			t.Fatalf("chunk of %d bytes", len(c.GetData()))
		}
		got = append(got, c.GetData()...)
	}
	if string(got) != in {
		t.Fatalf("got %d bytes, want %d", len(got), len(in))
	}
	m.wg.Wait()
}

// oddReader returns reads of 1, 2, 3, … 4999 bytes in turn.
type oddReader struct {
	r io.Reader
	n int
}

func (o *oddReader) Read(p []byte) (int, error) {
	o.n = o.n%4999 + 1
	if len(p) > o.n {
		p = p[:o.n]
	}
	return o.r.Read(p)
}

// A journalctl that exits non-zero (agent/execx reports the status once the
// output is drained) ends the stream with that error after the data, not
// with the empty error of a normal end.
func TestJournalExitStatusEndsTheStream(t *testing.T) {
	s := newChanSink()
	failed := errors.New("journalctl exited with status 1")
	j := &fakeJournal{available: true, out: `{"ts":1,"unit":"a.service","priority":"err","text":"x"}` + "\n",
		wrap: func(r io.Reader) io.Reader { return io.MultiReader(r, iotest.ErrReader(failed)) }}
	e := New(Options{SystemLogs: true, Journal: j, Send: s.send, Clock: testClock()})
	e.HandleHub(journalRequest(11, "", ""))
	if c := s.next(t); c.GetEof() || string(c.GetData()) != j.out {
		t.Fatalf("chunk = %v", c)
	}
	if c := s.next(t); !c.GetEof() || c.GetError() != failed.Error() {
		t.Fatalf("eof chunk = %v", c)
	}
}

// OVP_SYSTEM_LOGS=true on a build without a journal reader is logged at
// start-up, like an unreadable journal; off or available logs nothing.
func TestSystemLogsWarnWhenNotServable(t *testing.T) {
	for _, c := range []struct {
		name string
		on   bool
		j    JournalBackend
		want string
	}{
		{"not built", true, nil, JournalNotBuilt},
		{"unreadable", true, statusJournal{&fakeJournal{status: "no access"}}, "no access"},
		{"off", false, nil, ""},
		{"available", true, &fakeJournal{available: true}, ""},
	} {
		var buf bytes.Buffer
		New(Options{SystemLogs: c.on, Journal: c.j, Logger: slog.New(slog.NewTextHandler(&buf, nil)), Clock: testClock()})
		got := buf.String()
		if c.want == "" && got != "" || c.want != "" && (strings.Count(got, "\n") != 1 || !strings.Contains(got, "level=WARN") || !strings.Contains(got, c.want)) {
			t.Errorf("%s: logged %q", c.name, got)
		}
	}
}
