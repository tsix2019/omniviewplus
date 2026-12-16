package deep

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// JournalEntry is the data of one "log" event of the journal stream.
type JournalEntry struct {
	TS       int64  `json:"ts"`
	Unit     string `json:"unit"`
	Priority string `json:"priority"`
	Text     string `json:"text"`
}

const (
	// maxJournalLine bounds one NDJSON line from the agent; the agent's
	// largest converted line fits one LogChunk (validate.MaxLogChunkBytes).
	maxJournalLine = validate.MaxLogChunkBytes
	maxJournalText = 8 << 10 // bytes; a longer text is cut and ends in "…"
	maxJournalUnit = 256     // characters
)

// cleanJournalText removes from s what display.CleanMultiline removes
// (control characters, invalid UTF-8, bidi controls; CR becomes LF) but
// keeps tabs, then cuts it to maxJournalText bytes with "…" at the end.
func cleanJournalText(s string) string {
	parts := strings.Split(s, "\t")
	for i, p := range parts {
		// The limit is in characters; len(p) bytes never cuts anything.
		parts[i] = display.CleanMultiline(p, len(p))
	}
	s = strings.Join(parts, "\t")
	if len(s) > maxJournalText {
		cut := maxJournalText
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

// parseJournalEntry decodes one NDJSON line from the agent. The agent has
// cleaned it already; the hub cleans it again because it does not trust the
// agent (D2).
func parseJournalEntry(raw []byte, nowMS int64) (JournalEntry, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return JournalEntry{}, false
	}
	var e JournalEntry
	if json.Unmarshal(raw, &e) != nil {
		return JournalEntry{}, false
	}
	if e.TS <= 0 {
		e.TS = nowMS
	}
	if !validate.JournalPriority(e.Priority) {
		e.Priority = "info"
	}
	e.Unit = display.Clean(strings.ReplaceAll(e.Unit, "\n", " "), maxJournalUnit)
	e.Text = cleanJournalText(e.Text)
	return e, true
}

// lineSplitter reassembles newline-delimited records from arbitrary chunks.
// A record longer than maxJournalLine is dropped as a whole.
type lineSplitter struct {
	buf  []byte
	skip bool // inside an oversized record: drop until the next newline
}

func (l *lineSplitter) push(data []byte) [][]byte {
	var out [][]byte
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			if !l.skip {
				l.buf = append(l.buf, data...)
				if len(l.buf) > maxJournalLine {
					l.buf, l.skip = nil, true
				}
			}
			return out
		}
		part := data[:i]
		data = data[i+1:]
		if l.skip {
			l.skip = false
			continue
		}
		if len(l.buf)+len(part) > maxJournalLine {
			l.buf = nil
			continue
		}
		line := append(l.buf, part...)
		l.buf = nil
		out = append(out, line)
	}
	return out
}

// rest returns the unfinished last record, if any.
func (l *lineSplitter) rest() []byte {
	if l.skip {
		l.skip = false
		return nil
	}
	r := l.buf
	l.buf = nil
	return r
}

// journalLogs streams the systemd journal of a device: one "log" event per
// entry. Access rules, limits, keep-alives, credential re-checks and
// shutdown are those of container logs (serveLogStream).
func (s *Service) journalLogs(w http.ResponseWriter, r *http.Request) error {
	if err := checkLogAccess(r, "system logs"); err != nil {
		return err
	}
	q := r.URL.Query()
	unit, priority := q.Get("unit"), q.Get("priority")
	if unit != "" && !validate.UnitName(unit) {
		return api.Error(http.StatusBadRequest, "bad_request", "invalid unit name")
	}
	if priority != "" && !validate.JournalPriority(priority) {
		return api.Error(http.StatusBadRequest, "bad_request",
			"priority must be one of emerg, alert, crit, err, warning, notice, info, debug")
	}
	// tail is held to the container-log limit (validate.MaxLogTail).
	tail, follow, err := parseLogQuery(r)
	if err != nil {
		return err
	}
	id, err := s.deviceID(r)
	if err != nil {
		return err
	}

	var split lineSplitter
	decode := func(ev ingest.LogEvent) []any {
		lines := split.push(ev.Data)
		if ev.EOF {
			if rest := split.rest(); len(rest) > 0 {
				lines = append(lines, rest)
			}
		}
		var out []any
		for _, line := range lines {
			if e, ok := parseJournalEntry(line, s.clk.Now().UnixMilli()); ok {
				out = append(out, e)
			}
		}
		return out
	}
	return s.serveLogStream(w, r, id, logStreamRequest{
		open: func(ctx context.Context) (*ingest.LogStream, error) {
			return s.logs.OpenJournalLog(ctx, id, unit, priority, tail, follow)
		},
		noCapability: "the agent does not offer system logs: set OVP_SYSTEM_LOGS=true on the agent (full Linux agent with journalctl)",
		auditAction:  "journal.logs",
		auditDetail:  map[string]any{"unit": unit, "priority": priority, "tail": tail, "follow": follow},
		decode:       decode,
	})
}
