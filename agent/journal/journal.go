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
	"regexp"
	"strconv"
	"strings"
	"sync"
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

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// fieldText decodes one journal field value. journalctl prints a string, an
// array of byte values (binary or non-UTF-8 data) or, for a field that
// occurs several times, an array of such values. null (a field over 4096
// bytes) and anything else yield false.
func fieldText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	switch raw[0] {
	case '"':
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return "", false
		}
		return s, true
	case '[':
		var nums []int
		if json.Unmarshal(raw, &nums) == nil {
			b := make([]byte, len(nums))
			for i, n := range nums {
				b[i] = byte(n)
			}
			return string(b), true
		}
		var parts []json.RawMessage
		if json.Unmarshal(raw, &parts) == nil && len(parts) > 0 {
			return fieldText(parts[0])
		}
	}
	return "", false
}

// clean makes s safe to show: valid UTF-8, no ANSI colour sequences, no
// control characters except tab and newline, at most max bytes.
func clean(s string, max int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = ansiRe.ReplaceAllString(s, "")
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
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return Line{}, false
	}
	msg, present := m["MESSAGE"]
	if !present {
		return Line{}, false
	}
	l := Line{Priority: "info"}
	if string(bytes.TrimSpace(msg)) == "null" {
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
}

// Status returns StatusAvailable, or the reason the journal cannot be read.
func (r *Reader) Status() string {
	if r.Runner == nil || !r.Runner.Look(Command) {
		return "journalctl not found"
	}
	if r.CanRead != nil && !r.CanRead() {
		return "the agent user may not read the system journal (it needs the systemd-journal group; run 'ovp-agent install' again)"
	}
	return StatusAvailable
}

// Available reports whether the journal can be read.
func (r *Reader) Available() bool { return r.Status() == StatusAvailable }

// Logs starts journalctl and returns its entries as newline-delimited JSON,
// one Line per line. Closing the result stops journalctl.
func (r *Reader) Logs(ctx context.Context, unit, priority string, tail uint32, follow bool) (io.ReadCloser, error) {
	// The request was validated when it arrived; check again right before
	// the values become command-line arguments.
	if (unit != "" && !validate.UnitName(unit)) || (priority != "" && !validate.JournalPriority(priority)) {
		return nil, ErrInvalid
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
	pr, pw := io.Pipe()
	s := &stream{src: src, pr: pr}
	go s.pump(pw)
	return s, nil
}

// stream converts journalctl output on the fly.
type stream struct {
	src  io.ReadCloser
	pr   *io.PipeReader
	once sync.Once
}

func (s *stream) Read(p []byte) (int, error) { return s.pr.Read(p) }

func (s *stream) Close() error {
	s.once.Do(func() {
		s.pr.Close()  // unblocks a pending write in pump
		s.src.Close() // kills journalctl, which ends pump's read
	})
	return nil
}

// pump reads journalctl output line by line and writes converted lines to
// pw. Output is handed on as soon as no more input is buffered, so a quiet
// "follow" stream is never held back, while a burst is passed on in batches.
func (s *stream) pump(pw *io.PipeWriter) {
	br := bufio.NewReaderSize(s.src, maxLineBytes)
	var out bytes.Buffer
	flush := func() bool {
		if out.Len() == 0 {
			return true
		}
		_, err := pw.Write(out.Bytes())
		out.Reset()
		return err == nil
	}
	for {
		line, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			// An entry larger than the buffer: drop it up to its newline.
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
			line = nil
		}
		if l, ok := Convert(line); ok {
			if js, mErr := json.Marshal(l); mErr == nil {
				out.Write(js)
				out.WriteByte('\n')
			}
		}
		if err != nil {
			flush()
			if errors.Is(err, io.EOF) {
				pw.Close()
			} else {
				pw.CloseWithError(err)
			}
			return
		}
		if br.Buffered() == 0 || out.Len() >= flushBytes {
			if !flush() {
				return
			}
		}
	}
}
