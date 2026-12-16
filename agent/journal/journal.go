// Package journal reads the systemd journal through journalctl and turns
// every entry into one compact JSON line. journalctl is started directly with
// a fixed argument list; unit and priority are checked against a whitelist
// before they are used.
package journal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	// Command is the program that is started.
	Command = "journalctl"
	// StatusAvailable is what Reader.Status returns when the journal can be read.
	StatusAvailable = "available"

	maxLineBytes = 256 << 10 // one journalctl output line; larger entries are skipped
	maxTextBytes = 8 << 10   // message text kept per entry
	maxUnitBytes = 256
	flushBytes   = 16 << 10 // converted output is handed on at least this often

	oversizeText = "[message larger than 4096 bytes, omitted by journalctl]"
)

// ErrInvalid is returned for a unit or priority that fails validation.
var ErrInvalid = errors.New("journal: invalid unit or priority")

// ErrNoAccess is returned by Logs when this process may not read the system
// journal. journalctl would then show only the agent user's own entries
// (none) and end like an empty journal, so the stream is refused instead.
// The text is shown to the user as it is. With a Reader.Hint (the remedy,
// which depends on how the agent was installed) Logs returns a new error
// with this text, ": " and the hint.
var ErrNoAccess = errors.New("the agent user may not read the system journal (it needs the systemd-journal group)")

// Args builds the journalctl argument list. unit and priority must already
// be validated; empty values leave the option out.
func Args(unit, priority string, tail uint32, follow bool) []string {
	args := []string{"-o", "json", "--no-pager", "-n", strconv.FormatUint(uint64(tail), 10)}
	if follow {
		args = append(args, "-f")
	}
	if unit != "" {
		args = append(args, "-u", unit)
	}
	if priority != "" {
		args = append(args, "-p", priority)
	}
	return args
}

// Line is one journal entry as sent to the hub.
type Line struct {
	TS       int64  `json:"ts"`       // Unix milliseconds, 0 when unknown
	Unit     string `json:"unit"`     // unit the entry is about, or the program name
	Priority string `json:"priority"` // emerg..debug
	Text     string `json:"text"`
}

// unitFields are tried in order. UNIT/USER_UNIT are set by systemd on its
// own messages about a unit ("Failed to start x.service"); the _SYSTEMD_*
// fields name the unit of the process that logged.
var unitFields = []string{"UNIT", "USER_UNIT", "_SYSTEMD_USER_UNIT", "_SYSTEMD_UNIT", "SYSLOG_IDENTIFIER", "_COMM"}

// stripANSI removes ANSI CSI sequences (colours and the like): ESC [,
// parameter bytes 0-9 ; ?, intermediate bytes " " to "/", a final byte "@"
// to "~". An incomplete sequence is kept; clean then drops its ESC.
func stripANSI(s string) string {
	if !strings.Contains(s, "\x1b[") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == '?') {
				j++
			}
			for j < len(s) && s[j] >= ' ' && s[j] <= '/' {
				j++
			}
			if j < len(s) && s[j] >= '@' && s[j] <= '~' {
				i = j + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// fieldText decodes one journal field value, as encoding/json decodes it
// into an any. journalctl prints a string, an array of byte values (binary
// or non-UTF-8 data) or, for a field that occurs several times, an array of
// such values, of which the first is used. null (a field over 4096 bytes)
// and anything else yield false.
func fieldText(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case []any:
		b := make([]byte, len(v))
		for i, e := range v {
			n, ok := e.(float64)
			if !ok || n < 0 || n > 255 || n != float64(int(n)) {
				return fieldText(v[0]) // not a byte array
			}
			b[i] = byte(n)
		}
		return string(b), true
	}
	return "", false
}

// omitted reports whether journalctl left a field's value out: null (a
// field over 4096 bytes), also as the first value of a field that occurs
// more than once.
func omitted(v any) bool {
	if a, ok := v.([]any); ok && len(a) > 0 {
		v = a[0]
	}
	return v == nil
}

// clean makes s safe to show: valid UTF-8, no ANSI colour sequences, no
// control characters except tab and newline, at most max bytes.
func clean(s string, max int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = stripANSI(s)
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = strings.TrimRight(s, "\n")
	if len(s) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

// Convert turns one line of "journalctl -o json" output into a Line. It
// reports false for anything that is not a journal entry with a MESSAGE
// (blank lines, hints such as "-- No entries --", damaged JSON).
func Convert(raw []byte) (Line, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return Line{}, false
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return Line{}, false
	}
	msg, present := m["MESSAGE"]
	if !present {
		return Line{}, false
	}
	l := Line{Priority: "info"}
	if omitted(msg) {
		l.Text = oversizeText
	} else {
		s, _ := fieldText(msg)
		l.Text = clean(s, maxTextBytes)
	}
	if s, ok := fieldText(m["__REALTIME_TIMESTAMP"]); ok {
		if us, err := strconv.ParseInt(s, 10, 64); err == nil && us > 0 {
			l.TS = us / 1000
		}
	}
	if s, ok := fieldText(m["PRIORITY"]); ok {
		if n, err := strconv.Atoi(s); err == nil {
			if name := validate.JournalPriorityName(n); name != "" {
				l.Priority = name
			}
		}
	}
	for _, k := range unitFields {
		if s, ok := fieldText(m[k]); ok && s != "" {
			l.Unit = strings.ReplaceAll(clean(s, maxUnitBytes), "\n", " ")
			break
		}
	}
	return l, true
}

// Reader streams the journal. The zero value is not usable: set Runner.
type Reader struct {
	Runner execx.Streamer
	// CanRead reports whether this process may read the system journal.
	// nil means yes.
	CanRead func() bool
	// Hint, when set, says how to grant the access for this kind of install
	// (for example "re-run the install script with --enable-journal"). It is
	// asked only when CanRead says no, and its text follows ErrNoAccess's in
	// Status and in the error of Logs.
	Hint func() string
}

// noAccess is ErrNoAccess, or its text followed by the Hint.
func (r *Reader) noAccess() error {
	if r.Hint != nil {
		if h := r.Hint(); h != "" {
			return errors.New(ErrNoAccess.Error() + ": " + h)
		}
	}
	return ErrNoAccess
}

// Status returns StatusAvailable, or the reason the journal cannot be read.
func (r *Reader) Status() string {
	if r.Runner == nil || !r.Runner.Look(Command) {
		return "journalctl not found"
	}
	if r.CanRead != nil && !r.CanRead() {
		return r.noAccess().Error()
	}
	return StatusAvailable
}

// Available reports whether the journal can be read.
func (r *Reader) Available() bool { return r.Status() == StatusAvailable }

// Logs starts journalctl and returns its entries as newline-delimited JSON,
// one Line per line. The caller must always Close the result, also after
// reading io.EOF: Close stops journalctl and releases the process. Logs
// returns ErrNoAccess, without starting anything, when CanRead says the
// journal is not readable (checked again on every call).
func (r *Reader) Logs(ctx context.Context, unit, priority string, tail uint32, follow bool) (io.ReadCloser, error) {
	// The request was validated when it arrived; check again right before
	// the values become command-line arguments.
	if (unit != "" && !validate.UnitName(unit)) || (priority != "" && !validate.JournalPriority(priority)) {
		return nil, ErrInvalid
	}
	if r.CanRead != nil && !r.CanRead() {
		return nil, r.noAccess()
	}
	if tail > validate.MaxLogTail {
		tail = validate.MaxLogTail
	}
	if tail == 0 && !follow {
		return io.NopCloser(strings.NewReader("")), nil
	}
	if r.Runner == nil {
		return nil, execx.ErrNotFound
	}
	src, err := r.Runner.Start(ctx, Command, Args(unit, priority, tail, follow)...)
	if err != nil {
		return nil, err
	}
	return newStream(src), nil
}

// stream converts journalctl output on the fly, as it is read: Read
// converts the lines that are already buffered and hands them on, so a quiet
// "follow" stream is never held back, while a burst is passed on in batches
// of about flushBytes. No goroutine and no pipe are needed.
type stream struct {
	src io.ReadCloser
	br  *bufio.Reader
	out bytes.Buffer // converted lines not read yet
	enc *json.Encoder
	err error // the input's end (io.EOF) or read error, once reached
}

func newStream(src io.ReadCloser) *stream {
	s := &stream{src: src, br: bufio.NewReaderSize(src, maxLineBytes)}
	// Without HTML escaping "<", ">" and "&" stay one byte each, so a line
	// is at most about twice maxTextBytes plus the unit (see
	// TestLargestLineFitsOneLogChunk).
	s.enc = json.NewEncoder(&s.out)
	s.enc.SetEscapeHTML(false)
	return s
}

// Read returns converted lines. Only one goroutine may call it; Close may
// be called from another one and ends a Read that waits for journalctl.
func (s *stream) Read(p []byte) (int, error) {
	for s.out.Len() == 0 && s.err == nil {
		s.convert()
	}
	if s.out.Len() > 0 {
		return s.out.Read(p)
	}
	return 0, s.err
}

// Close kills journalctl (through the execx stream), which also ends a
// pending Read. It may be called more than once.
func (s *stream) Close() error { return s.src.Close() }

// convert reads and converts input lines until none is buffered any more,
// the output reaches flushBytes or the input ends.
func (s *stream) convert() {
	for {
		line, err := s.br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			// An entry larger than the buffer: drop it up to its newline.
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = s.br.ReadSlice('\n')
			}
			line = nil
		}
		if l, ok := Convert(line); ok {
			s.enc.Encode(l) // writes the line and its newline; a Line always encodes
		}
		if err != nil {
			s.err = err
			return
		}
		if s.br.Buffered() == 0 || s.out.Len() >= flushBytes {
			return
		}
	}
}
