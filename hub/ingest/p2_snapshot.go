package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	snapshotsPerMinute = 6
	snapshotRateWindow = time.Minute
)

// snapshotStore is the part of *store.Store the sink needs.
type snapshotStore interface {
	SaveInventory(ctx context.Context, deviceID int64, kind string, json []byte) error
	GetSnapshot(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error)
}

// snapshotSink validates, rate-limits, cleans and stores Snapshot frames.
// It runs on the agent's read loop.
type snapshotSink struct {
	st   snapshotStore
	clk  clock.Clock
	rate *rateWindow
	on   func(deviceID int64, kind string, updatedAtMS int64) // may be nil
	// timeout bounds the wait for the store, as for inventory documents
	// (see session.saveInventory); 0 means inventoryWriteTimeout. initP2
	// copies it and log from the Hub once, in New: a test that changes
	// Hub.invTimeout or Hub.log afterwards must set these fields as well.
	timeout time.Duration
	log     *slog.Logger // nil means slog.Default()
}

// handle reports whether the snapshot was stored. Frames that are invalid
// or over the limit are dropped silently: they never close the connection.
// gate is the session's writeGate (nil: none): while an earlier write of the
// session is pending the frame is dropped at once.
func (s *snapshotSink) handle(ctx context.Context, gate *writeGate, deviceID int64, snap *ovpv1.Snapshot) bool {
	// The cheap checks and the rate limit come before the JSON is parsed,
	// so a flood of frames costs next to nothing.
	if snap == nil || !validate.SnapshotKind(snap.GetKind()) ||
		len(snap.GetJson()) == 0 || len(snap.GetJson()) > validate.MaxSnapshotBytes {
		return false
	}
	kind := snap.GetKind()
	if !s.rate.allow(strconv.FormatInt(deviceID, 10)+"/"+kind, s.clk.Now()) {
		return false
	}
	if err := validate.Snapshot(snap); err != nil {
		s.logger().Debug("ingest: invalid snapshot", "device", deviceID, "kind", kind, "err", err)
		return false
	}
	doc, err := cleanSnapshotJSON(snap.GetJson())
	if err != nil || len(doc) > validate.MaxSnapshotBytes {
		s.logger().Debug("ingest: invalid snapshot", "device", deviceID, "kind", kind, "err", err)
		return false
	}

	timeout := s.timeout
	if timeout <= 0 {
		timeout = inventoryWriteTimeout
	}
	on := s.on
	st, clk := s.st, s.clk
	// The closure only uses its own variables and returns its result: after
	// a timeout it may still be running.
	at, err := waitBounded(ctx, gate, timeout, func(ctx context.Context) (int64, error) {
		if err := st.SaveInventory(ctx, deviceID, kind, doc); err != nil {
			return 0, err
		}
		if on == nil {
			return 0, nil
		}
		// The stored time, so the callback and GET .../snapshots agree.
		_, at, err := st.GetSnapshot(ctx, deviceID, kind)
		if err != nil {
			at = clk.Now().UnixMilli()
		}
		return at, nil
	})
	switch {
	case err == nil:
	case errors.Is(err, errWritePending):
		s.logger().Debug("ingest: earlier store write still pending, snapshot dropped", "device", deviceID, "kind", kind)
		return false
	case errors.Is(err, context.DeadlineExceeded):
		// A write that was already committing when the wait ended is still
		// applied: the snapshot is then stored but never announced. The
		// agent's next snapshot (on change, at least every 10 minutes)
		// announces it.
		s.logger().Warn("ingest: snapshot write timed out, frame dropped", "device", deviceID, "kind", kind)
		return false
	case errors.Is(err, context.Canceled), errors.Is(err, store.ErrNotFound):
		s.logger().Debug("ingest: cannot save snapshot", "device", deviceID, "kind", kind, "err", err)
		return false
	default:
		s.logger().Error("ingest: cannot save snapshot", "device", deviceID, "kind", kind, "err", err)
		return false
	}
	if on != nil {
		on(deviceID, kind, at)
	}
	return true
}

func (s *snapshotSink) logger() *slog.Logger {
	if s.log != nil {
		return s.log
	}
	return slog.Default()
}

// snapshotSpaces maps the whitespace control characters to a space.
var snapshotSpaces = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")

// cleanSnapshotJSON passes every string of a valid JSON document, object
// keys included, through display.Clean: control characters, invalid UTF-8
// and bidi controls are removed (decision D2), as for every other text an
// agent supplies. When nothing has to change it returns doc itself;
// otherwise a compact re-encoding that keeps the key order and the exact
// text of every number. Invalid UTF-8 becomes U+FFFD, which can make the
// result longer than doc: callers check the size again.
func cleanSnapshotJSON(doc []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	// The decoder turns invalid UTF-8 into U+FFFD, so it cannot be seen in
	// the decoded strings: a document with any must be re-encoded.
	changed := !utf8.Valid(doc)
	out := make([]byte, 0, len(doc))
	type level struct {
		object bool
		n      int // tokens seen at this level (keys and values for objects)
	}
	var stack []level
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if d, ok := tok.(json.Delim); ok && (d == '}' || d == ']') {
			stack = stack[:len(stack)-1]
			out = append(out, byte(d))
			continue
		}
		if len(stack) > 0 {
			top := &stack[len(stack)-1]
			switch {
			case top.object && top.n%2 == 1:
				out = append(out, ':')
			case top.n > 0:
				out = append(out, ',')
			}
			top.n++
		}
		switch v := tok.(type) {
		case json.Delim:
			out = append(out, byte(v))
			stack = append(stack, level{object: v == '{'})
		case string:
			// Line breaks and tabs become spaces first, so the words of a
			// multi-line field stay apart once control characters go.
			c := display.Clean(snapshotSpaces.Replace(v), len(v))
			if c != v {
				changed = true
			}
			out = appendJSONString(out, c)
		case json.Number:
			out = append(out, v...)
		case bool:
			out = strconv.AppendBool(out, v)
		case nil:
			out = append(out, "null"...)
		}
	}
	if !changed {
		return doc, nil
	}
	return out, nil
}

// appendJSONString appends s as a JSON string. s has been cleaned, so it is
// valid UTF-8 without control characters; only quotes and backslashes need
// escaping (anything else below 0x20 is escaped too, to stay valid).
func appendJSONString(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		case c < 0x20:
			b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xf])
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}
