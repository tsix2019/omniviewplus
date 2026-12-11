package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Recheck accepts live credentials of the same user, refuses revoked ones
// and never extends a session: a stream cannot send the renewed cookie.
func TestRecheck(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	id, _, err := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}
	plain, _, err := e.svc.CreateAPIToken(ctx, e.uid, "t", "read", nil)
	if err != nil {
		t.Fatal(err)
	}
	cookieReq := httptest.NewRequest("GET", "/api/v1/stream", nil)
	cookieReq.Header.Set("Cookie", SessionCookie+"="+id)
	tokenReq := httptest.NewRequest("GET", "/api/v1/stream", nil)
	tokenReq.Header.Set("Authorization", "Bearer "+plain)

	e.clk.Advance(100 * time.Hour) // past half of SessionTTL: Authenticate would renew
	before, _ := e.st.SessionByHash(ctx, HashSessionID(id))
	for name, r := range map[string]*http.Request{"cookie": cookieReq, "token": tokenReq} {
		if err := e.svc.Recheck(r, e.uid); err != nil {
			t.Fatalf("%s: Recheck = %v; want nil", name, err)
		}
		if err := e.svc.Recheck(r, e.uid+1); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("%s: Recheck for another user = %v; want ErrUnauthenticated", name, err)
		}
	}
	after, _ := e.st.SessionByHash(ctx, HashSessionID(id))
	if after.ExpiresAt != before.ExpiresAt {
		t.Fatalf("Recheck extended the session from %d to %d", before.ExpiresAt, after.ExpiresAt)
	}

	if err := e.svc.Logout(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Recheck(cookieReq, e.uid); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("after logout Recheck = %v", err)
	}
	disableRoot(t, e)
	if err := e.svc.Recheck(tokenReq, e.uid); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("disabled user Recheck = %v", err)
	}
	if err := e.svc.Recheck(httptest.NewRequest("GET", "/", nil), e.uid); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("no credentials Recheck = %v", err)
	}
}
