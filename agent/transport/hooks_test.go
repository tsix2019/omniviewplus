package transport

import (
	"testing"
	"time"
)

func TestHooksReportSentAndDisconnect(t *testing.T) {
	sent := make(chan time.Time, 16)
	lost := make(chan error, 16)
	h := newHarness(t, func(_ *harness, o *Options) {
		o.OnReportSent = func(at time.Time) { sent <- at }
		o.OnConnError = func(err error) { lost <- err }
	})
	hc := h.connect()

	// The report collected at start-up waited for Welcome and goes out now.
	recv(t, hc.reports, "the backfilled report")
	if at := recv(t, sent, "OnReportSent for the backfilled report"); !at.Equal(t0) {
		t.Errorf("OnReportSent(%v), want the collection time %v", at, t0)
	}

	// A live report.
	h.advance(defaultInterval)
	recv(t, hc.reports, "the live report")
	if at := recv(t, sent, "OnReportSent for the live report"); !at.Equal(t0.Add(defaultInterval)) {
		t.Errorf("OnReportSent(%v), want %v", at, t0.Add(defaultInterval))
	}

	hc.drop()
	if err := recv(t, lost, "OnConnError"); err == nil {
		t.Error("OnConnError must carry the error that ended the connection")
	}
	recv(t, h.disc, "the test hook after OnConnError")
}

// The final close after a protocol mismatch (4001) reaches OnConnError too,
// so the status file shows why the agent stopped connecting.
func TestOnConnErrorOnProtocolMismatch(t *testing.T) {
	lost := make(chan error, 16)
	h := newHarness(t, func(h *harness, o *Options) {
		h.hub.closeAfterHello.Store(4001)
		o.OnConnError = func(err error) { lost <- err }
	})
	h.hub.accept()
	if err := recv(t, lost, "OnConnError after close code 4001"); err == nil {
		t.Error("OnConnError must carry the close error")
	}
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after close code 4001")
	}
}
