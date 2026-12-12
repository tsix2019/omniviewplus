package sso

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newFlowService(t *testing.T, publicURL string) (*Service, *clock.Fake) {
	t.Helper()
	box, err := secret.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	return New(Options{Secret: box, Clock: clk, PublicURL: publicURL}), clk
}

func TestFlow_RoundTrip(t *testing.T) {
	s, _ := newFlowService(t, "https://mon.example.com")
	f, err := s.newFlow(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.State) < 43 || len(f.Nonce) < 43 || len(f.Verifier) < 43 {
		t.Fatalf("tokens too short: %+v", f)
	}
	g, _ := s.newFlow(0)
	if f.State == g.State || f.Nonce == g.Nonce || f.Verifier == g.Verifier {
		t.Fatal("two flows share random values")
	}
	v, err := s.sealFlow(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.openFlow(v)
	if err != nil {
		t.Fatalf("openFlow: %v", err)
	}
	if got != f {
		t.Fatalf("round trip: got %+v, want %+v", got, f)
	}
}

func TestFlow_Expiry(t *testing.T) {
	s, clk := newFlowService(t, "https://mon.example.com")
	f, _ := s.newFlow(0)
	v, _ := s.sealFlow(f)

	clk.Advance(flowTTL - time.Second)
	if _, err := s.openFlow(v); err != nil {
		t.Fatalf("one second before expiry: %v", err)
	}
	clk.Advance(2 * time.Second)
	if _, err := s.openFlow(v); !errors.Is(err, errFlowExpired) {
		t.Fatalf("after expiry: err = %v, want errFlowExpired", err)
	}
}

func TestFlow_RejectsForgery(t *testing.T) {
	s, _ := newFlowService(t, "https://mon.example.com")
	other, _ := newFlowService(t, "https://mon.example.com") // different master key
	f, _ := s.newFlow(0)
	v, _ := s.sealFlow(f)

	flipped := []byte(v)
	if flipped[10] == 'A' {
		flipped[10] = 'B'
	} else {
		flipped[10] = 'A'
	}
	for name, value := range map[string]string{
		"tampered":      string(flipped),
		"not base64":    "!!!",
		"empty":         "",
		"plain json":    "eyJzIjoiYSJ9",
		"truncated":     v[:len(v)/2],
		"other hub key": mustSeal(t, other, f),
	} {
		if _, err := s.openFlow(value); err == nil || errors.Is(err, errFlowExpired) {
			t.Errorf("%s: err = %v, want a non-expiry error", name, err)
		}
	}
}

// The flow cookie is sealed under its own key (derived from the master key
// for this purpose only), so a value the master key sealed for another use,
// such as the stored client secret, never opens as a flow, and a flow
// cookie never unseals as a stored secret.
func TestFlow_PurposeKey(t *testing.T) {
	s, _ := newFlowService(t, "https://mon.example.com")
	f, _ := s.newFlow(0)
	plain, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := s.opt.Secret.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.openFlow(base64.RawURLEncoding.EncodeToString(sealed)); err == nil {
		t.Fatal("a value sealed with the master key opened as a flow cookie")
	}
	v, _ := s.sealFlow(f)
	raw, _ := base64.RawURLEncoding.DecodeString(v)
	if _, err := s.opt.Secret.Unseal(raw); err == nil {
		t.Fatal("a flow cookie unsealed with the master key")
	}
}

func mustSeal(t *testing.T, s *Service, f flowState) string {
	t.Helper()
	v, err := s.sealFlow(f)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFlow_CookieAttributes(t *testing.T) {
	// Secure follows the request (api.IsHTTPS), not public_url: httptest.NewRequest
	// sets r.TLS for an https target and leaves it nil for http.
	for _, c := range []struct {
		target string
		secure bool
	}{
		{"https://hub.test/api/v1/auth/oidc/start", true},
		{"http://hub.test/api/v1/auth/oidc/start", false},
	} {
		s, _ := newFlowService(t, "https://mon.example.com")
		f, _ := s.newFlow(0)
		req := httptest.NewRequest(http.MethodGet, c.target, nil)
		rec := httptest.NewRecorder()
		if err := s.setFlowCookie(rec, req, f); err != nil {
			t.Fatal(err)
		}
		cs := rec.Result().Cookies()
		if len(cs) != 1 {
			t.Fatalf("cookies = %d", len(cs))
		}
		ck := cs[0]
		if ck.Name != flowCookieName || ck.Path != flowCookiePath || !ck.HttpOnly ||
			ck.SameSite != http.SameSiteLaxMode || ck.MaxAge != 600 || ck.Secure != c.secure {
			t.Fatalf("%s: cookie = %+v", c.target, ck)
		}
		if got, err := s.openFlow(ck.Value); err != nil || got != f {
			t.Fatalf("cookie value does not open: %v", err)
		}

		rec = httptest.NewRecorder()
		s.clearFlowCookie(rec, req)
		cl := rec.Result().Cookies()[0]
		if cl.Name != flowCookieName || cl.MaxAge >= 0 || cl.Value != "" || cl.Path != flowCookiePath || cl.Secure != c.secure {
			t.Fatalf("clear cookie = %+v", cl)
		}
	}
}
