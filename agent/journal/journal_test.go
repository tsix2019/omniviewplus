package journal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestArgs(t *testing.T) {
	cases := []struct {
		unit, priority string
		tail           uint32
		follow         bool
		want           string
	}{
		{"", "", 100, false, "-o json --no-pager -n 100"},
		{"", "", 0, true, "-o json --no-pager -n 0 -f"},
		{"nginx.service", "", 50, true, "-o json --no-pager -n 50 -f -u nginx.service"},
		{"", "err", 10, false, "-o json --no-pager -n 10 -p err"},
		{"ssh.service", "warning", 1000, true, "-o json --no-pager -n 1000 -f -u ssh.service -p warning"},
	}
	for _, c := range cases {
		if got := strings.Join(Args(c.unit, c.priority, c.tail, c.follow), " "); got != c.want {
			t.Errorf("Args(%q, %q, %d, %v) = %q, want %q", c.unit, c.priority, c.tail, c.follow, got, c.want)
		}
	}
}

func fixtureLines(t *testing.T) [][]byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/journal.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for _, l := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(l)) > 0 {
			out = append(out, l)
		}
	}
	return out
}

var fixtureWant = []Line{
	{TS: 1790000000123, Unit: "nginx.service", Priority: "info", Text: "2026/12/10 12:00:00 [notice] 812#812: signal process started"},
	{TS: 1790000001000, Unit: "backup.service", Priority: "err", Text: "Failed to start backup.service - Nightly backup."},
	{TS: 1790000002500, Unit: "kernel", Priority: "warning", Text: "EXT4-fs (sda1): warning: mounting fs with errors, running e2fsck is recommended"},
	{TS: 1790000003000, Unit: "app.service", Priority: "err", Text: "failed"},
	{TS: 1790000004000, Unit: "dump.service", Priority: "info", Text: "[message larger than 4096 bytes, omitted by journalctl]"},
	{TS: 1790000005000, Unit: "syncthing.service", Priority: "notice", Text: `Completed initial scan of sendreceive folder "Photos" (abcde-fghij)`},
}

func TestConvertFixtures(t *testing.T) {
	lines := fixtureLines(t)
	if len(lines) != len(fixtureWant) {
		t.Fatalf("fixture has %d lines, want %d", len(lines), len(fixtureWant))
	}
	for i, raw := range lines {
		got, ok := Convert(raw)
		if !ok {
			t.Errorf("line %d not converted", i+1)
			continue
		}
		if got != fixtureWant[i] {
			t.Errorf("line %d:\n got  %+v\n want %+v", i+1, got, fixtureWant[i])
		}
	}
}

func TestConvertRejectsNoise(t *testing.T) {
	for _, raw := range []string{
		"", "   ", "-- No entries --", "{broken", "[1,2,3]", `"text"`,
		`{"PRIORITY":"6","_SYSTEMD_UNIT":"a.service"}`, // no MESSAGE
	} {
		if l, ok := Convert([]byte(raw)); ok {
			t.Errorf("Convert(%q) = %+v, want rejected", raw, l)
		}
	}
}

func TestConvertCleansFields(t *testing.T) {
	// Out-of-range priority, missing timestamp, no unit at all.
	l, ok := Convert([]byte(`{"PRIORITY":"9","MESSAGE":"x"}`))
	if !ok || l.Priority != "info" || l.TS != 0 || l.Unit != "" || l.Text != "x" {
		t.Fatalf("got %+v ok=%v", l, ok)
	}
	// A field that occurs more than once is an array: the first value wins.
	l, _ = Convert([]byte(`{"MESSAGE":["first","second"],"_COMM":"cron"}`))
	if l.Text != "first" || l.Unit != "cron" {
		t.Fatalf("got %+v", l)
	}
	// Control characters are removed, tabs and inner newlines are kept, the
	// trailing newline is dropped.
	l, _ = Convert([]byte(`{"MESSAGE":"a\u0007b\tc\nd\n"}`))
	if l.Text != "ab\tc\nd" {
		t.Fatalf("text = %q", l.Text)
	}
	// Invalid UTF-8 delivered as a byte array never breaks the output.
	l, _ = Convert([]byte(`{"MESSAGE":[111,107,255,254]}`))
	if js, err := json.Marshal(l); err != nil || !strings.HasPrefix(l.Text, "ok") || !json.Valid(js) {
		t.Fatalf("text = %q err = %v", l.Text, err)
	}
	// Long messages are cut on a character boundary.
	long := strings.Repeat("中", 4000) // 12000 bytes
	l, _ = Convert([]byte(`{"MESSAGE":"` + long + `"}`))
	if len(l.Text) > maxTextBytes+len("…") || !strings.HasSuffix(l.Text, "…") || strings.ContainsRune(l.Text, '\uFFFD') {
		t.Fatalf("len = %d, suffix ok = %v", len(l.Text), strings.HasSuffix(l.Text, "…"))
	}
}

func readLines(t *testing.T, r io.Reader) []Line {
	t.Helper()
	var out []Line
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var l Line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("output line %q: %v", sc.Text(), err)
		}
		out = append(out, l)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func fixtureStreamer(t *testing.T, extra string) *execxtest.FakeStreamer {
	t.Helper()
	raw, err := os.ReadFile("testdata/journal.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	return &execxtest.FakeStreamer{Open: func(string, []string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(extra + string(raw))), nil
	}}
}

func TestReaderStreamsNDJSON(t *testing.T) {
	fs := fixtureStreamer(t, "-- Journal begins at Mon 2026-11-02 --\n\n{broken\n")
	r := &Reader{Runner: fs}
	rc, err := r.Logs(context.Background(), "nginx.service", "err", 50, true)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if got := readLines(t, rc); !reflect.DeepEqual(got, fixtureWant) {
		t.Fatalf("lines = %+v", got)
	}
	calls := fs.Calls()
	want := []string{"journalctl", "-o", "json", "--no-pager", "-n", "50", "-f", "-u", "nginx.service", "-p", "err"}
	if len(calls) != 1 || !reflect.DeepEqual(calls[0], want) {
		t.Fatalf("started %v, want %v", calls, want)
	}
}

func TestReaderRejectsBadInputWithoutStartingAnything(t *testing.T) {
	fs := &execxtest.FakeStreamer{}
	r := &Reader{Runner: fs}
	for _, c := range [][2]string{{"-f", ""}, {"a;b", ""}, {"nginx*", ""}, {"", "loud"}, {"", "-p"}} {
		if _, err := r.Logs(context.Background(), c[0], c[1], 10, false); !errors.Is(err, ErrInvalid) {
			t.Errorf("Logs(unit=%q, priority=%q): err = %v, want ErrInvalid", c[0], c[1], err)
		}
	}
	if n := len(fs.Calls()); n != 0 {
		t.Fatalf("%d commands started for invalid input", n)
	}
}

func TestReaderTailHandling(t *testing.T) {
	fs := &execxtest.FakeStreamer{}
	r := &Reader{Runner: fs}
	rc, err := r.Logs(context.Background(), "", "", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(rc); len(b) != 0 || len(fs.Calls()) != 0 {
		t.Fatalf("tail=0 without follow must not start journalctl (out=%q calls=%v)", b, fs.Calls())
	}
	rc, err = r.Logs(context.Background(), "", "", 5000, false)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, rc)
	rc.Close()
	if got := strings.Join(fs.Calls()[0], " "); got != "journalctl -o json --no-pager -n 1000" {
		t.Fatalf("started %q, want tail clamped to 1000", got)
	}
}

type closeSpy struct {
	io.Reader
	closed  atomic.Bool
	onClose func()
}

func (c *closeSpy) Close() error {
	if c.closed.CompareAndSwap(false, true) && c.onClose != nil {
		c.onClose()
	}
	return nil
}

func TestReaderFollowAndClose(t *testing.T) {
	pr, pw := io.Pipe()
	spy := &closeSpy{Reader: pr, onClose: func() { pr.Close() }}
	fs := &execxtest.FakeStreamer{Open: func(string, []string) (io.ReadCloser, error) { return spy, nil }}
	rc, err := (&Reader{Runner: fs}).Logs(context.Background(), "", "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	// A line written by the "process" arrives without waiting for more input.
	go pw.Write(append(fixtureLines(t)[0], '\n'))
	br := bufio.NewReader(rc)
	first, err := br.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var l Line
	if err := json.Unmarshal(first, &l); err != nil || l != fixtureWant[0] {
		t.Fatalf("first line = %s (%v)", first, err)
	}
	rc.Close()
	rc.Close() // idempotent
	if !spy.closed.Load() {
		t.Fatal("closing the stream must close (kill) the source")
	}
}

func TestReaderSkipsOversizedEntry(t *testing.T) {
	huge := `{"MESSAGE":"` + strings.Repeat("x", maxLineBytes+1024) + `"}` + "\n"
	fs := fixtureStreamer(t, huge)
	rc, err := (&Reader{Runner: fs}).Logs(context.Background(), "", "", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if got := readLines(t, rc); !reflect.DeepEqual(got, fixtureWant) {
		t.Fatalf("got %d lines, want the %d fixture lines only", len(got), len(fixtureWant))
	}
}

func TestReaderStatus(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	if r := (&Reader{Runner: &execxtest.FakeStreamer{Missing: true}, CanRead: yes}); r.Available() || r.Status() != "journalctl not found" {
		t.Fatalf("missing journalctl: %q", r.Status())
	}
	// The remedy depends on the install type (the caller's Hint); without one
	// the text still names the group.
	if r := (&Reader{Runner: &execxtest.FakeStreamer{}, CanRead: no}); r.Available() || r.Status() != ErrNoAccess.Error() ||
		!strings.Contains(r.Status(), "systemd-journal") {
		t.Fatalf("no permission: %q", r.Status())
	}
	hint := func() string { return "re-run the install script with --enable-journal" }
	if r := (&Reader{Runner: &execxtest.FakeStreamer{}, CanRead: no, Hint: hint}); r.Available() ||
		r.Status() != ErrNoAccess.Error()+": re-run the install script with --enable-journal" {
		t.Fatalf("no permission, with hint: %q", r.Status())
	}
	if r := (&Reader{Runner: &execxtest.FakeStreamer{}, CanRead: no, Hint: func() string { return "" }}); r.Status() != ErrNoAccess.Error() {
		t.Fatalf("no permission, empty hint: %q", r.Status())
	}
	if r := (&Reader{Runner: &execxtest.FakeStreamer{}, CanRead: yes, Hint: func() string { panic("hint asked although readable") }}); !r.Available() || r.Status() != StatusAvailable {
		t.Fatalf("available: %q", r.Status())
	}
	if r := (&Reader{Runner: &execxtest.FakeStreamer{}}); !r.Available() {
		t.Fatal("a nil CanRead means readable")
	}
	if r := (&Reader{}); r.Available() {
		t.Fatal("a Reader without a Runner is not available")
	}
}

// Without read access journalctl would show only the agent user's own
// entries and end like an empty journal; Logs refuses instead, with a text
// the user can act on, and starts nothing. CanRead is asked on every call.
func TestReaderRefusesWithoutAccess(t *testing.T) {
	fs := fixtureStreamer(t, "")
	readable := false
	r := &Reader{Runner: fs, CanRead: func() bool { return readable }, Hint: func() string { return "fix it" }}
	for _, follow := range []bool{false, true} {
		_, err := r.Logs(context.Background(), "", "", 10, follow)
		if err == nil || err.Error() != ErrNoAccess.Error()+": fix it" {
			t.Fatalf("follow=%v: err = %v, want ErrNoAccess's text with the hint", follow, err)
		}
	}
	if _, err := (&Reader{Runner: fs, CanRead: func() bool { return false }}).Logs(context.Background(), "", "", 10, false); err != ErrNoAccess {
		t.Fatalf("without a hint: err = %v, want ErrNoAccess", err)
	}
	if n := len(fs.Calls()); n != 0 {
		t.Fatalf("%d commands started without access", n)
	}
	readable = true
	rc, err := r.Logs(context.Background(), "", "", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if got := readLines(t, rc); len(got) != len(fixtureWant) {
		t.Fatalf("got %d lines once readable", len(got))
	}
}

func TestConvertRejectsOutOfRangeBytes(t *testing.T) {
	for _, raw := range []string{`[111,256]`, `[-1,107]`, `[111,107,1000]`} {
		l, ok := Convert([]byte(`{"MESSAGE":` + raw + `,"_COMM":` + raw + `}`))
		if !ok || l.Text != "" || l.Unit != "" {
			t.Errorf("%s: got %+v ok=%v, want an entry with no text and no unit", raw, l, ok)
		}
	}
	if l, _ := Convert([]byte(`{"MESSAGE":[0,111,255]}`)); !strings.HasPrefix(l.Text, "o") {
		t.Errorf("bytes 0 and 255 are valid: text = %q", l.Text)
	}
}

// A field that occurs more than once with an omitted (null) first value is
// treated like a single omitted value.
func TestConvertOmittedFirstValue(t *testing.T) {
	for _, raw := range []string{`null`, `[null,"x"]`, `[ null ]`} {
		if l, ok := Convert([]byte(`{"MESSAGE":` + raw + `}`)); !ok || l.Text != oversizeText {
			t.Errorf("MESSAGE %s: got %+v ok=%v", raw, l, ok)
		}
	}
	if l, _ := Convert([]byte(`{"MESSAGE":["x",null]}`)); l.Text != "x" {
		t.Errorf("first value wins: %q", l.Text)
	}
}

func TestReaderDoesNotEscapeHTML(t *testing.T) {
	fs := &execxtest.FakeStreamer{Open: func(string, []string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(`{"MESSAGE":"a<b>&c"}` + "\n")), nil
	}}
	rc, err := (&Reader{Runner: fs}).Logs(context.Background(), "", "", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	out, _ := io.ReadAll(rc)
	if !bytes.Contains(out, []byte(`"text":"a<b>&c"`)) {
		t.Fatalf("output = %s", out)
	}
}

// agent/deep sends a journal stream in chunks of at most 32 KiB that end on
// a line boundary, so one converted line must fit in 32 KiB (and so in the
// protocol's MaxLogChunkBytes of 64 KiB). The worst case doubles every byte
// of the text and the unit when encoded (quotes, backslashes, tabs,
// newlines, U+2028).
func TestLargestLineFitsOneLogChunk(t *testing.T) {
	worst := func(n int) string {
		var b strings.Builder
		for b.Len() < n {
			b.WriteString(`\"\\\t\n\u2028<>&`)
		}
		return b.String()
	}
	raw := `{"__REALTIME_TIMESTAMP":"9223372036854775807","PRIORITY":"0","MESSAGE":"` + worst(64<<10) +
		`","UNIT":"` + worst(4<<10) + `"}` + "\n"
	fs := &execxtest.FakeStreamer{Open: func(string, []string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(raw)), nil
	}}
	rc, err := (&Reader{Runner: fs}).Logs(context.Background(), "", "", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	out, _ := io.ReadAll(rc)
	if len(out) == 0 || bytes.Count(out, []byte("\n")) != 1 {
		t.Fatalf("want exactly one line, got %d bytes", len(out))
	}
	if len(out) > 32<<10 || len(out) > validate.MaxLogChunkBytes {
		t.Fatalf("worst-case line is %d bytes, more than one 32 KiB log chunk", len(out))
	}
	t.Logf("worst-case line: %d bytes", len(out))
}

func TestStripANSI(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                    "plain",
		"\x1b[31mred\x1b[0m":       "red",
		"\x1b[1;32;?25hx":          "x",
		"a\x1b[2 qb":               "ab", // an intermediate byte
		"\x1b[":                    "\x1b[",
		"\x1b[12":                  "\x1b[12", // incomplete: kept, clean drops the ESC
		"\x1b[1\x01m":              "\x1b[1\x01m",
		"\x1bXnot csi":             "\x1bXnot csi",
		"\x1b[31m\x1b[1m中\x1b[0m文": "中文",
	} {
		if got := stripANSI(in); got != want {
			t.Errorf("stripANSI(%q) = %q, want %q", in, got, want)
		}
	}
}

// A Read waiting for journalctl ends when the stream is closed from another
// goroutine, as agent/deep does on cancel and at the time limit.
func TestReaderCloseEndsPendingRead(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	spy := &closeSpy{Reader: pr, onClose: func() { pr.Close() }}
	fs := &execxtest.FakeStreamer{Open: func(string, []string) (io.ReadCloser, error) { return spy, nil }}
	rc, err := (&Reader{Runner: fs}).Logs(context.Background(), "", "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := rc.Read(make([]byte, 100))
		done <- err
	}()
	rc.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Read returned no error after Close")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read still blocked after Close")
	}
}

// Lines are passed on in batches: a burst larger than flushBytes arrives in
// several reads, each ending on a line boundary, and a last line without a
// newline is still converted.
func TestReaderBatchesBursts(t *testing.T) {
	var in strings.Builder
	for i := 0; in.Len() < 4*flushBytes; i++ {
		fmt.Fprintf(&in, `{"MESSAGE":"line %d %s"}`+"\n", i, strings.Repeat("z", 200))
	}
	in.WriteString(`{"MESSAGE":"last"}`)
	fs := &execxtest.FakeStreamer{Open: func(string, []string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(in.String())), nil
	}}
	rc, err := (&Reader{Runner: fs}).Logs(context.Background(), "", "", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	var all bytes.Buffer
	reads := 0
	buf := make([]byte, 1<<20)
	for {
		n, err := rc.Read(buf)
		if n > 0 {
			reads++
			if n > flushBytes+1024 || buf[n-1] != '\n' {
				t.Fatalf("read %d: %d bytes, not a batch of whole lines", reads, n)
			}
			all.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if reads < 4 {
		t.Fatalf("%d reads for %d input bytes, want batches of about %d", reads, in.Len(), flushBytes)
	}
	got := readLines(t, &all)
	if n := strings.Count(in.String(), "\n") + 1; len(got) != n || got[n-1].Text != "last" {
		t.Fatalf("got %d lines, want %d ending with \"last\"", len(got), n)
	}
}

// journalctl failing (execx reports its exit status after the output) ends
// the converted stream with that error, after the entries it did print, so
// the viewer sees a failure instead of an empty or complete-looking log.
func TestReaderPassesOnExitStatus(t *testing.T) {
	failed := errors.New("journalctl exited with status 1")
	fs := &execxtest.FakeStreamer{Open: func(string, []string) (io.ReadCloser, error) {
		first := append(fixtureLines(t)[0], '\n')
		return io.NopCloser(io.MultiReader(bytes.NewReader(first), iotest.ErrReader(failed))), nil
	}}
	rc, err := (&Reader{Runner: fs}).Logs(context.Background(), "", "", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	out, err := io.ReadAll(rc)
	if !errors.Is(err, failed) {
		t.Fatalf("err = %v, want the exit status", err)
	}
	if got := readLines(t, bytes.NewReader(out)); !reflect.DeepEqual(got, fixtureWant[:1]) {
		t.Fatalf("lines before the error = %+v", got)
	}
	if _, again := rc.Read(make([]byte, 8)); !errors.Is(again, failed) {
		t.Fatalf("Read after the error: %v", again)
	}
}
