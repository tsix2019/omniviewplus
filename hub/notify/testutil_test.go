package notify

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type captured struct {
	Method, Path, RawQuery string
	Header                 http.Header
	Body                   string
}

// captureServer answers every request with the given status and body and
// reports what it received.
func captureServer(t *testing.T, status int, reply string) (*httptest.Server, <-chan captured) {
	t.Helper()
	ch := make(chan captured, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ch <- captured{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, Header: r.Header.Clone(), Body: string(b)}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, ch
}

// recv waits for a value; the timeout only turns a hang into a failure.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for value")
		panic("unreachable")
	}
}

// unregister removes a channel type; tests use it to clean up stubs.
func unregister(typ string) {
	regMu.Lock()
	delete(registry, typ)
	regMu.Unlock()
}
