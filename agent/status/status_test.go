package status

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := fi.Mode().Perm(); perm != 0o644 {
			t.Fatalf("mode = %v, want 0644", perm)
		}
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
	w := New(path, "0.5.0", "https://alice:s3cret@mon.example.com:8443/ovp?k=v#frag", clock.NewFake(t0), slog.New(slog.DiscardHandler))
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
	if s := string(b); strings.Contains(s, "alice") || strings.Contains(s, "s3cret") || strings.Contains(s, "k=v") || strings.Contains(s, "frag") {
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

// dialError returns the error net/http gives for a failed request to rawURL,
// wrapped the way coder/websocket wraps it. net/http masks only the password
// ("alice:***@"); a user name alone, such as a token, is printed as is.
func dialError(t *testing.T, rawURL string) error {
	t.Helper()
	refused := errors.New("dial tcp 192.0.2.1:8443: connect: connection refused")
	c := &http.Client{Transport: &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) { return nil, refused },
	}}
	resp, err := c.Get(rawURL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("request succeeded")
	}
	return fmt.Errorf("failed to WebSocket dial: %w", err)
}

// last_error carries dial errors, which embed the dialled URL; the file is
// world-readable, so no user info, query or fragment may reach it.
func TestLastErrorHasNoUserInfo(t *testing.T) {
	cases := []struct{ hub, secret string }{
		{"https://ovptok9f3e@mon.example.com:8443/ovp", "ovptok9f3e"},
		{"https://alice:s3cret@mon.example.com:8443/ovp", "alice"},
	}
	for _, tc := range cases {
		path := filepath.Join(t.TempDir(), "status.json")
		w := New(path, "0.5.0", tc.hub, clock.NewFake(t0), slog.New(slog.DiscardHandler))
		writes := make(chan File, 4)
		w.onWrite = func(f File) { writes <- f }
		err := dialError(t, tc.hub+"/ws/agent?probe=1#x")
		if !strings.Contains(err.Error(), tc.secret) {
			t.Fatalf("test premise: net/http no longer prints %q in %q", tc.secret, err)
		}
		w.Disconnected(err)
		stop := w.Start(context.Background())
		f := nextWrite(t, writes)
		b, rerr := readSettled(path)
		stop()
		if rerr != nil {
			t.Fatal(rerr)
		}
		for _, leak := range []string{tc.secret, "s3cret", "***@", "probe=1", "#x"} {
			if strings.Contains(string(b), leak) {
				t.Errorf("hub %s: status file contains %q: %s", tc.hub, leak, b)
			}
		}
		if !strings.Contains(f.LastError, "https://mon.example.com:8443/ovp/ws/agent") || !strings.Contains(f.LastError, "connection refused") {
			t.Errorf("hub %s: last_error lost its useful part: %q", tc.hub, f.LastError)
		}
	}
	// Scheme-less forms of the hub's user info and URLs of other hosts too.
	w := New(filepath.Join(t.TempDir(), "s.json"), "v", "https://ovptok9f3e@mon.example.com", clock.NewFake(t0), nil)
	w.Disconnected(errors.New(`proxy ovptok9f3e@mon.example.com refused; see http://bob:pw@other.example.org/x?token=1`))
	w.mu.Lock()
	got := w.cur.LastError
	w.mu.Unlock()
	for _, leak := range []string{"ovptok9f3e", "bob", "pw@", "token=1"} {
		if strings.Contains(got, leak) {
			t.Errorf("last_error contains %q: %q", leak, got)
		}
	}
}

func TestReportedKeepsTheLatestTime(t *testing.T) {
	w := New(filepath.Join(t.TempDir(), "s.json"), "v", "h", clock.NewFake(t0), nil)
	w.Reported(t0.Add(10 * time.Second))
	w.Reported(t0) // a backfilled report collected earlier
	w.mu.Lock()
	got := w.cur.LastReportAt
	w.mu.Unlock()
	if got != t0.Unix()+10 {
		t.Fatalf("LastReportAt = %d, want %d: an older report must not move it back", got, t0.Unix()+10)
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

// readSettled reads the status file, retrying briefly: the writer may replace
// it again right away (a pending Disconnected triggers a second write), and on
// Windows reading a file while it is renamed over fails with a sharing
// violation.
func readSettled(path string) ([]byte, error) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		b, err := os.ReadFile(path)
		if err == nil || time.Now().After(deadline) {
			return b, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}
