// Package status writes the agent's connection state to a small JSON file
// for local tools such as the LuCI page (phase 3 spec 2.2). On OpenWrt the
// file lives on a RAM disk, so the periodic rewrite costs no flash wear.
package status

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Interval is how often the file is rewritten when nothing changed.
const Interval = 30 * time.Second

// maxErrorLen bounds last_error.
const maxErrorLen = 256

// File is the JSON document. Times are Unix seconds; LastReportAt stays 0
// until the first report has been sent.
type File struct {
	Version      string `json:"version"`
	PID          int    `json:"pid"`
	Connected    bool   `json:"connected"`
	DeviceID     int64  `json:"device_id"`
	Hub          string `json:"hub"`
	LastError    string `json:"last_error"`
	LastReportAt int64  `json:"last_report_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

// Write replaces path atomically: readers see the old or the new document,
// never a partial one. The directory is created when missing.
func Write(path string, f File) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".status-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Read loads a status file.
func Read(path string) (File, error) {
	var f File
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	err = json.Unmarshal(b, &f)
	return f, err
}

// Writer keeps the current state and writes it every Interval and whenever
// connected, device_id or last_error change. A nil *Writer ignores all calls,
// which is what New returns when no status file is configured.
type Writer struct {
	path string
	clk  clock.Clock
	log  *slog.Logger

	mu   sync.Mutex
	cur  File
	wake chan struct{}

	lastErr string     // owned by the run goroutine: last write error, logged once
	onWrite func(File) // test hook, called after every successful write
}

// New returns nil when path is empty.
func New(path, version, hub string, clk clock.Clock, log *slog.Logger) *Writer {
	if path == "" {
		return nil
	}
	if clk == nil {
		clk = clock.Real()
	}
	if log == nil {
		log = slog.Default()
	}
	return &Writer{
		path: path,
		clk:  clk,
		log:  log,
		cur:  File{Version: version, PID: os.Getpid(), Hub: withoutUserInfo(hub)},
		wake: make(chan struct{}, 1),
	}
}

// withoutUserInfo drops any user name and password from the hub URL: the
// status file is world-readable. A URL that does not parse is left out.
func withoutUserInfo(hub string) string {
	u, err := url.Parse(hub)
	if err != nil {
		return ""
	}
	u.User = nil
	return u.String()
}

// Connected records a Welcome from the hub.
func (w *Writer) Connected(deviceID int64) {
	if w == nil {
		return
	}
	w.update(func(f *File) {
		f.Connected = true
		f.DeviceID = deviceID
		f.LastError = ""
	})
}

// Disconnected records a failed connection attempt or a lost connection.
// The device ID of the last session is kept.
func (w *Writer) Disconnected(err error) {
	if w == nil {
		return
	}
	msg := "connection closed"
	if err != nil {
		msg = validate.CleanString(err.Error(), maxErrorLen)
	}
	w.update(func(f *File) {
		f.Connected = false
		f.LastError = msg
	})
}

// Reported records when the last sent report was collected. It does not
// trigger a write by itself.
func (w *Writer) Reported(at time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.cur.LastReportAt = at.Unix()
	w.mu.Unlock()
}

func (w *Writer) update(fn func(*File)) {
	w.mu.Lock()
	before := w.cur
	fn(&w.cur)
	changed := before != w.cur
	w.mu.Unlock()
	if changed {
		select {
		case w.wake <- struct{}{}:
		default: // a write is already pending
		}
	}
}

// Start writes the file at once and then keeps it current until ctx is
// done or stop is called. stop waits until the file has been removed.
func (w *Writer) Start(ctx context.Context) (stop func()) {
	if w == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.run(ctx)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

func (w *Writer) run(ctx context.Context) {
	t := w.clk.NewTicker(Interval)
	defer t.Stop()
	w.write()
	for {
		select {
		case <-ctx.Done():
			// A missing file tells local tools that the agent is not running.
			if err := os.Remove(w.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				w.log.Warn("cannot remove the status file", "path", w.path, "err", err)
			}
			return
		case <-w.wake:
			w.write()
		case <-t.C():
			w.write()
		}
	}
}

func (w *Writer) write() {
	w.mu.Lock()
	f := w.cur
	w.mu.Unlock()
	f.UpdatedAt = w.clk.Now().Unix()
	if err := Write(w.path, f); err != nil {
		if msg := err.Error(); msg != w.lastErr {
			w.lastErr = msg
			w.log.Warn("cannot write the status file", "path", w.path, "err", err)
		}
		return
	}
	w.lastErr = ""
	if w.onWrite != nil {
		w.onWrite(f)
	}
}
