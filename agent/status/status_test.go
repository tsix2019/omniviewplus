package status

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

var t0 = time.Unix(1_790_000_000, 0)

func nextWrite(t *testing.T, ch <-chan File) File {
	t.Helper()
	select {
	case f := <-ch:
		return f
	case <-time.After(5 * time.Second): // only fails a stuck test
		t.Fatal("timed out waiting for a status write")
	}
	return File{}
}

func TestWriteIsAtomicAndUsesTheSpecKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run", "ovp-agent") // does not exist yet
	path := filepath.Join(dir, "status.json")
	in := File{Version: "0.5.0", PID: 1234, Connected: true, DeviceID: 12, Hub: "https://mon.example.com",
		LastReportAt: 1790000000, UpdatedAt: 1790000005}
	if err := Write(path, in); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"connected", "device_id", "hub", "last_error", "last_report_at", "pid", "updated_at", "version"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	if out, err := Read(path); err != nil || out != in {
		t.Fatalf("Read = %+v, %v; want %+v", out, err, in)
	}
	if err := Write(path, File{Version: "0.5.1"}); err != nil {
		t.Fatal(err)
	}
	if out, _ := Read(path); out.Version != "0.5.1" {
		t.Fatalf("overwrite failed: %+v", out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory holds %d entries (%v), want only status.json", len(entries), err)
	}
}

func TestWriterLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	clk := clock.NewFake(t0)
	w := New(path, "0.5.0", "https://mon.example.com", clk, slog.New(slog.DiscardHandler))
	writes := make(chan File, 16)
	w.onWrite = func(f File) { writes <- f }
	stop := w.Start(context.Background())
	t.Cleanup(stop)

	first := nextWrite(t, writes)
	want := File{Version: "0.5.0", PID: os.Getpid(), Hub: "https://mon.example.com", UpdatedAt: t0.Unix()}
	if first != want {
		t.Fatalf("first write = %+v, want %+v", first, want)
	}
	if onDisk, err := Read(path); err != nil || onDisk != first {
		t.Fatalf("file = %+v, %v", onDisk, err)
	}
	clk.BlockUntil(1) // the 30-second ticker is armed

	w.Connected(12)
	if f := nextWrite(t, writes); !f.Connected || f.DeviceID != 12 || f.UpdatedAt != t0.Unix() {
		t.Fatalf("after Connected: %+v", f)
	}

	// A sent report is not a state change: it appears with the next periodic write.
	w.Reported(t0.Add(5 * time.Second))
	clk.Advance(Interval)
	if f := nextWrite(t, writes); f.LastReportAt != t0.Unix()+5 || f.UpdatedAt != t0.Unix()+30 {
		t.Fatalf("periodic write = %+v", f)
	}

	refused := errors.New("dial tcp 192.0.2.1:443: connect: connection refused")
	w.Disconnected(refused)
	if f := nextWrite(t, writes); f.Connected || f.DeviceID != 12 || f.LastError != refused.Error() {
		t.Fatalf("after Disconnected: %+v", f)
	}

	// The same failure again changes nothing, so the next write is the periodic one.
	w.Disconnected(refused)
	clk.Advance(Interval)
	if f := nextWrite(t, writes); f.UpdatedAt != t0.Unix()+60 {
		t.Fatalf("unexpected write: %+v", f)
	}

	w.Connected(12)
	if f := nextWrite(t, writes); !f.Connected || f.LastError != "" {
		t.Fatalf("after reconnect: %+v", f)
	}

	stop()
	stop() // idempotent
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status file left behind after stop: %v", err)
	}
}

func TestDisconnectedCutsLongErrors(t *testing.T) {
	w := New(filepath.Join(t.TempDir(), "s.json"), "v", "h", clock.NewFake(t0), nil)
	w.Disconnected(errors.New(strings.Repeat("x", 1000) + "\nsecond line"))
	w.mu.Lock()
	got := w.cur.LastError
	w.mu.Unlock()
	if n := len([]rune(got)); n > maxErrorLen || strings.Contains(got, "\n") {
		t.Fatalf("LastError has %d runes / newline: %q", n, got)
	}
}

// The file is world-readable (0644), so user info in the hub URL
// (https://user:pass@host, which config.Validate accepts) must not reach it.
func TestHubUserInfoIsNotWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	w := New(path, "0.5.0", "https://alice:s3cret@mon.example.com:8443/ovp", clock.NewFake(t0), slog.New(slog.DiscardHandler))
	writes := make(chan File, 1)
	w.onWrite = func(f File) { writes <- f }
	stop := w.Start(context.Background())
	defer stop()
	if f := nextWrite(t, writes); f.Hub != "https://mon.example.com:8443/ovp" {
		t.Fatalf("hub = %q, want the URL without user info", f.Hub)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "alice") || strings.Contains(s, "s3cret") {
		t.Fatalf("status file leaks the hub credentials: %s", s)
	}
	for _, hub := range []string{"https://mon.example.com", "http://10.0.0.2:8080", ""} {
		if got := New(path, "v", hub, clock.NewFake(t0), nil).cur.Hub; got != hub {
			t.Errorf("hub %q stored as %q, want it unchanged", hub, got)
		}
	}
	if got := New(path, "v", "://user:pw@x", clock.NewFake(t0), nil).cur.Hub; got != "" {
		t.Errorf("unparsable hub stored as %q, want empty", got)
	}
}

func TestNilWriterIsSafe(t *testing.T) {
	w := New("", "0.5.0", "https://h", nil, nil)
	if w != nil {
		t.Fatal("New with an empty path must return nil")
	}
	w.Connected(1)
	w.Disconnected(errors.New("x"))
	w.Reported(t0)
	stop := w.Start(context.Background())
	stop()
}
