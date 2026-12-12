//go:build linux

package upgradehelper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The agent's side: a request appears under its final name only once it is
// complete, and a result written by the helper reads back.
func TestResultRoundTrip(t *testing.T) {
	spool := filepath.Join(t.TempDir(), "upgrade")
	if err := os.Mkdir(spool, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadResult(spool); ok || err != nil {
		t.Fatalf("ReadResult without a result = %v, %v; want false, nil", ok, err)
	}

	id := NewRequestID()
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(id) || id == NewRequestID() {
		t.Fatalf("NewRequestID = %q, want 16 random hex digits", id)
	}
	req := Request{Action: ActionApply, Version: "0.2.0", ID: id}
	if err := WriteRequest(spool, req); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(spool)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != RequestName {
		t.Fatalf("spool holds %v, want only %s", entries, RequestName)
	}
	var got Request
	b, err := os.ReadFile(filepath.Join(spool, RequestName))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &got); err != nil || got != req {
		t.Fatalf("request = %+v, %v; want %+v", got, err, req)
	}

	want := Result{Action: ActionApply, Version: "0.2.0", ID: id, OK: false, Error: "nope"}
	sp := openTestSpool(t, spool)
	if err := writeResult(sp, want); err != nil {
		t.Fatal(err)
	}
	res, ok, err := ReadResult(spool)
	if err != nil || !ok || res != want {
		t.Fatalf("ReadResult = %+v, %v, %v; want %+v", res, ok, err, want)
	}
}

// A result the agent cannot trust to be the helper's (not a regular file,
// too large, not JSON) is an error, not a silent "no result yet".
func TestReadResultRefusesOddFiles(t *testing.T) {
	spool := t.TempDir()
	result := filepath.Join(spool, ResultName)
	if err := os.WriteFile(result, []byte(strings.Repeat("x", maxResultBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadResult(spool); err == nil {
		t.Error("an oversized result was accepted")
	}
	os.Remove(result)
	if err := os.Symlink("/etc/passwd", result); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadResult(spool); err == nil {
		t.Error("a symlinked result was accepted")
	}
}

// WriteRequest refuses what the helper would refuse anyway.
func TestWriteRequestBounds(t *testing.T) {
	spool := t.TempDir()
	if err := WriteRequest(spool, Request{Action: ActionApply, Version: strings.Repeat("1", MaxRequestBytes), ID: NewRequestID()}); err == nil {
		t.Error("an oversized request was written")
	}
	if entries, _ := os.ReadDir(spool); len(entries) != 0 {
		t.Errorf("left %v behind", entries)
	}
}

func openTestSpool(t *testing.T, dir string) *os.Root {
	t.Helper()
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}
