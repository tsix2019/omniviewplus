package transport

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestBackoffGrowsAndResetsAfterWelcome(t *testing.T) {
	h := newHarness(t, func(h *harness, _ *Options) { h.hub.reject.Store(500) })
	for i, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		recv(t, h.disc, "dial failure")
		s := h.sync()
		if got := s.NextDial.Sub(h.clk.Now()); got != want*time.Second {
			t.Fatalf("failure %d: retry in %v, want %v", i+1, got, want*time.Second)
		}
		if i < 7 {
			h.advance(want * time.Second)
		}
	}
	h.hub.reject.Store(0)
	h.advance(60 * time.Second)
	hc := h.connect()

	hc.drop()
	recv(t, h.disc, "disconnect")
	if s := h.sync(); s.NextDial.Sub(h.clk.Now()) != time.Second {
		t.Errorf("after a successful session the backoff must restart at 1s, got %v", s.NextDial.Sub(h.clk.Now()))
	}
}

func TestBadTokenRetriesEveryFiveMinutes(t *testing.T) {
	h := newHarness(t, func(h *harness, _ *Options) { h.hub.closeAfterHello.Store(4003) })
	h.hub.accept()
	if code := recv(t, h.disc, "disconnect"); code != CloseBadToken {
		t.Fatalf("close code = %d, want 4003", code)
	}
	if s := h.sync(); s.NextDial.Sub(h.clk.Now()) != 5*time.Minute {
		t.Fatalf("retry in %v, want 5m", s.NextDial.Sub(h.clk.Now()))
	}
	if s := h.advance(5*time.Minute - time.Second); s.Dialing || s.Connected {
		t.Errorf("one second before the retry: %+v, want no dial yet", s)
	}
	h.hub.closeAfterHello.Store(0)
	h.advance(time.Second)
	h.connect()
}

func TestHandshakeHTTPStatusIsMappedToCloseCode(t *testing.T) {
	cases := map[int32]struct {
		code websocket.StatusCode
		wait time.Duration
	}{
		401: {CloseBadToken, 5 * time.Minute},
		403: {CloseBadToken, 5 * time.Minute},
		429: {CloseRateLimited, 60 * time.Second},
	}
	for status, want := range cases {
		h := newHarness(t, func(h *harness, _ *Options) { h.hub.reject.Store(status) })
		if code := recv(t, h.disc, "dial failure"); code != want.code {
			t.Errorf("HTTP %d: treated as %d, want %d", status, code, want.code)
		}
		if s := h.sync(); s.NextDial.Sub(h.clk.Now()) != want.wait {
			t.Errorf("HTTP %d: retry in %v, want %v", status, s.NextDial.Sub(h.clk.Now()), want.wait)
		}
	}
}

func TestBadTokenFallsBackToEnrollment(t *testing.T) {
	fp := strings.Repeat("cd", 32)
	h := newHarness(t, func(h *harness, o *Options) {
		o.Token, o.EnrollToken, o.Fingerprint = "ovp_dev_stale", "ovp_enr_x", fp
		h.hub.closeAfterHello.Store(4003)
	})
	first := h.hub.accept()
	if first.hdr.Get("Authorization") != "Bearer ovp_dev_stale" {
		t.Fatalf("first attempt headers = %v", first.hdr)
	}
	recv(t, h.disc, "disconnect")
	h.hub.closeAfterHello.Store(0)
	h.advance(5 * time.Minute)
	second := h.hub.accept()
	if second.hdr.Get("X-OVP-Enroll") != "ovp_enr_x" || second.hdr.Get("X-OVP-Fingerprint") != fp || second.hdr.Get("Authorization") != "" {
		t.Errorf("second attempt headers = %v, want re-enrollment", second.hdr)
	}
}

func TestProtocolMismatchStopsReconnecting(t *testing.T) {
	h := newHarness(t, func(h *harness, _ *Options) { h.hub.closeAfterHello.Store(4001) })
	h.hub.accept()
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after close code 4001")
	}
	if !errors.Is(h.err, ErrProtocolMismatch) {
		t.Errorf("Run returned %v, want ErrProtocolMismatch", h.err)
	}
	// Run has returned, so its state may be read. One dial started, one
	// disconnect followed; a second dial would have bumped gen again.
	if h.c.gen != 2 {
		t.Errorf("gen = %d, want 2: the client dialled again after close code 4001", h.c.gen)
	}
	if n := h.hub.handshakes.Load(); n != 1 {
		t.Errorf("%d handshake requests reached the hub, want 1", n)
	}
}

func TestBadTokenWithoutEnrollTokenKeepsDeviceToken(t *testing.T) {
	h := newHarness(t, func(h *harness, _ *Options) { h.hub.closeAfterHello.Store(4003) })
	h.hub.accept()
	recv(t, h.disc, "disconnect")
	h.hub.closeAfterHello.Store(0)
	h.advance(5 * time.Minute)
	second := h.hub.accept()
	if got := second.hdr.Get("Authorization"); got != "Bearer ovp_dev_test" {
		t.Errorf("retry Authorization = %q, want the original device token", got)
	}
	if second.hdr.Get("X-OVP-Enroll") != "" {
		t.Errorf("retry sent enrollment headers: %v", second.hdr)
	}
}

func TestReplacedAndRateLimitedWaitAMinute(t *testing.T) {
	for _, code := range []int32{4008, 4029} {
		h := newHarness(t, func(h *harness, _ *Options) { h.hub.closeAfterHello.Store(code) })
		h.hub.accept()
		if got := recv(t, h.disc, "disconnect"); int32(got) != code {
			t.Errorf("close code = %d, want %d", got, code)
		}
		if s := h.sync(); s.NextDial.Sub(h.clk.Now()) != 60*time.Second {
			t.Errorf("code %d: retry in %v, want 60s", code, s.NextDial.Sub(h.clk.Now()))
		}
	}
}

func TestPingKeepsHealthyConnection(t *testing.T) {
	h := newHarness(t, func(h *harness, _ *Options) { h.pingEvery = 25 * time.Second })
	h.connect()
	h.advance(25 * time.Second) // first ping goes out
	recv(t, h.pongs, "pong")
	if s := h.advance(10 * time.Second); !s.Connected { // pong deadline at +35s
		t.Fatalf("the connection was dropped although the hub answered the ping: %+v", s)
	}
	select {
	case code := <-h.disc:
		t.Fatalf("unexpected disconnect with code %d", code)
	default:
	}
	h.advance(15 * time.Second) // second ping at +50s
	recv(t, h.pongs, "second pong")
}

func TestPingTimeoutDisconnects(t *testing.T) {
	h := newHarness(t, func(h *harness, _ *Options) {
		h.pingEvery = 25 * time.Second
		h.hub.noPong.Store(true)
	})
	h.connect()
	if s := h.advance(25 * time.Second); !s.Connected {
		t.Fatalf("at +25s: %+v", s)
	}
	if s := h.advance(9 * time.Second); !s.Connected {
		t.Fatalf("at +34s: %+v, want the connection kept until the pong deadline", s)
	}
	if s := h.advance(time.Second); s.Connected {
		t.Fatalf("at +35s: %+v, want the connection dropped (no pong for 10s)", s)
	}
	recv(t, h.disc, "disconnect")
}

func TestWelcomeTimeout(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.hub.accept()
	recv(t, hc.hellos, "Hello")
	if s := h.sync(); !s.Connected {
		t.Fatalf("after Hello: %+v", s)
	}
	if s := h.advance(14 * time.Second); !s.Connected {
		t.Fatalf("at +14s: %+v", s)
	}
	if s := h.advance(time.Second); s.Connected {
		t.Fatalf("at +15s: %+v, want the connection dropped (no Welcome)", s)
	}
	recv(t, h.disc, "disconnect")
}
