package api

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

// An open event stream must not outlive the credentials it was opened
// with: logout, session revocation (password change, TOTP disable) and
// disabling the user each end it within one keep-alive interval.
func TestStreamEndsWhenCredentialsAreRevoked(t *testing.T) {
	e := newEnv(t)
	srv := httptest.NewServer(e.h)
	t.Cleanup(srv.Close)

	open := func(a *actor) *bufio.Reader {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/v1/stream?topics=alerts", nil)
		if a.token != "" {
			req.Header.Set("Authorization", "Bearer "+a.token)
		} else {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: a.cookie})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cancel(); resp.Body.Close() })
		if resp.StatusCode != 200 {
			t.Fatalf("stream status = %d", resp.StatusCode)
		}
		rd := bufio.NewReader(resp.Body)
		if line, err := rd.ReadString('\n'); err != nil || line != ": ok\n" {
			t.Fatalf("first line = %q, %v", line, err)
		}
		rd.ReadString('\n') // blank line ending ": ok"
		return rd
	}
	// nextFrame returns the next frame, or "EOF" when the hub ended the stream.
	nextFrame := func(rd *bufio.Reader) string {
		var lines []string
		for {
			line, err := rd.ReadString('\n')
			if errors.Is(err, io.EOF) && len(lines) == 0 && line == "" {
				return "EOF"
			}
			if err != nil {
				t.Fatalf("read stream: %v", err)
			}
			if line = strings.TrimRight(line, "\n"); line == "" {
				return strings.Join(lines, "\n")
			}
			lines = append(lines, line)
		}
	}

	ctx := context.Background()
	kept := e.actor(t, auth.RoleViewer)
	loggedOut := e.actor(t, auth.RoleViewer)
	revoked := e.actor(t, auth.RoleViewer)
	disabled := e.tokenActor(t, auth.RoleViewer, "read")

	keptRd := open(kept)
	loggedOutRd := open(loggedOut)
	revokedRd := open(revoked)
	disabledRd := open(disabled)

	if err := e.srv.auth.Logout(ctx, loggedOut.cookie); err != nil {
		t.Fatal(err)
	}
	if err := e.st.DeleteUserSessions(ctx, revoked.id, ""); err != nil {
		t.Fatal(err)
	}
	yes := true
	if err := e.st.UpdateUserAdmin(ctx, disabled.id, nil, &yes); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(stream.KeepAliveInterval)

	if got := nextFrame(keptRd); got != ": keep-alive" {
		t.Fatalf("valid stream frame = %q; want a keep-alive", got)
	}
	for name, rd := range map[string]*bufio.Reader{"logged out": loggedOutRd, "revoked": revokedRd, "disabled": disabledRd} {
		if got := nextFrame(rd); got != "EOF" {
			t.Fatalf("%s stream frame = %q; want the stream to end", name, got)
		}
	}
	spin(t, "the ended streams to free their slots", func() bool {
		return e.srv.sse.Active(loggedOut.id) == 0 && e.srv.sse.Active(revoked.id) == 0 && e.srv.sse.Active(disabled.id) == 0
	})
	if e.srv.sse.Active(kept.id) != 1 {
		t.Fatal("the valid stream was closed")
	}
}
