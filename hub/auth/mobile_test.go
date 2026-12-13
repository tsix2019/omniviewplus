package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type mobileFixture struct {
	svc *Service
	st  *store.Store
	clk *clock.Fake
	uid int64
}

func newMobileFixture(t *testing.T) *mobileFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	uid, err := st.CreateUser(ctx, "pat", "x", "operator", false, 1)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return &mobileFixture{svc: NewService(st, box, clk), st: st, clk: clk, uid: uid}
}

func TestIssueMobileStoresOnlyHashes(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "Pixel 9", "android", "0.6.0")
	if err != nil {
		t.Fatalf("IssueMobile: %v", err)
	}
	if !strings.HasPrefix(toks.Token, MobileTokenPrefix) || len(toks.Token) != len(MobileTokenPrefix)+43 {
		t.Fatalf("token = %q", toks.Token)
	}
	if !strings.HasPrefix(toks.WidgetToken, WidgetTokenPrefix) || len(toks.WidgetToken) != len(WidgetTokenPrefix)+43 {
		t.Fatalf("widget token = %q", toks.WidgetToken)
	}
	if toks.Token[len(MobileTokenPrefix):] == toks.WidgetToken[len(WidgetTokenPrefix):] {
		t.Fatal("the two tokens share their random part")
	}
	var tokHash, wgtHash string
	if err := f.st.Reader().QueryRowContext(ctx,
		`SELECT token_hash, widget_token_hash FROM mobile_devices WHERE id = ?`, toks.DeviceID).Scan(&tokHash, &wgtHash); err != nil {
		t.Fatal(err)
	}
	if tokHash != ingest.HashToken(toks.Token) || wgtHash != ingest.HashToken(toks.WidgetToken) {
		t.Fatalf("stored hashes %q, %q do not match the tokens", tokHash, wgtHash)
	}
	if strings.Contains(tokHash+wgtHash, "ovp_") {
		t.Fatal("a plaintext token reached the database")
	}
}

func TestMobileTokenActsAsTheUser(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "iPhone", "ios", "")
	if err != nil {
		t.Fatal(err)
	}

	a, err := f.svc.AuthenticateToken(ctx, toks.Token)
	if err != nil {
		t.Fatalf("AuthenticateToken(phone token): %v", err)
	}
	want := Principal{UserID: f.uid, Username: "pat", Role: RoleOperator, ViaToken: true}
	if a.Principal != want || a.User == nil || a.User.ID != f.uid || a.SessionID != "" {
		t.Fatalf("principal = %+v; want %+v", a.Principal, want)
	}

	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+toks.Token)
	if a, err := f.svc.Authenticate(req); err != nil || a.Principal.UserID != f.uid {
		t.Fatalf("Authenticate(Bearer phone token) = %+v, %v", a, err)
	}

	// The widget token is not a general credential.
	if _, err := f.svc.AuthenticateToken(ctx, toks.WidgetToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("AuthenticateToken(widget token) err = %v; want ErrUnauthenticated", err)
	}
	wa, dev, err := f.svc.AuthenticateMobile(ctx, toks.WidgetToken)
	if err != nil || !wa.Principal.ReadOnly || !wa.Principal.ViaToken || dev.ID != toks.DeviceID {
		t.Fatalf("AuthenticateMobile(widget) = %+v, %+v, %v", wa, dev, err)
	}
	ma, dev, err := f.svc.AuthenticateMobile(ctx, toks.Token)
	if err != nil || ma.Principal.ReadOnly || dev.ID != toks.DeviceID || dev.Platform != "ios" {
		t.Fatalf("AuthenticateMobile(phone) = %+v, %+v, %v", ma, dev, err)
	}

	for _, bad := range []string{"", "ovp_pat_x", MobileTokenPrefix + strings.Repeat("A", 43), WidgetTokenPrefix + strings.Repeat("B", 43)} {
		if _, _, err := f.svc.AuthenticateMobile(ctx, bad); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("AuthenticateMobile(%q) err = %v; want ErrUnauthenticated", bad, err)
		}
	}
}

func TestMobileTokensDieWithTheDeviceAndTheUser(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "a", "android", "")
	if err != nil {
		t.Fatal(err)
	}

	disabled, enabled := true, false
	if err := f.st.UpdateUserAdmin(ctx, f.uid, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{toks.Token, toks.WidgetToken} {
		if _, _, err := f.svc.AuthenticateMobile(ctx, tok); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("disabled user, %s…: err = %v", tok[:8], err)
		}
	}
	if err := f.st.UpdateUserAdmin(ctx, f.uid, nil, &enabled); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.AuthenticateMobile(ctx, toks.Token); err != nil {
		t.Fatalf("re-enabled user: %v", err)
	}

	if err := f.st.DeleteMobileDevice(ctx, f.uid, toks.DeviceID); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{toks.Token, toks.WidgetToken} {
		if _, _, err := f.svc.AuthenticateMobile(ctx, tok); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("revoked device, %s…: err = %v", tok[:8], err)
		}
	}
}

func TestMobileTokenTouchesLastSeenOncePerMinute(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	start := f.clk.Now().UnixMilli()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "a", "android", "")
	if err != nil {
		t.Fatal(err)
	}
	lastSeen := func() int64 {
		d, err := f.st.MobileDeviceByTokenHash(ctx, ingest.HashToken(toks.Token))
		if err != nil {
			t.Fatal(err)
		}
		return d.LastSeen
	}

	f.clk.Advance(30 * time.Second)
	if _, _, err := f.svc.AuthenticateMobile(ctx, toks.Token); err != nil {
		t.Fatal(err)
	}
	if got := lastSeen(); got != start {
		t.Fatalf("last_seen = %d after 30 s; want unchanged %d", got, start)
	}
	f.clk.Advance(31 * time.Second)
	if _, _, err := f.svc.AuthenticateMobile(ctx, toks.WidgetToken); err != nil {
		t.Fatal(err)
	}
	if got, now := lastSeen(), f.clk.Now().UnixMilli(); got != now {
		t.Fatalf("last_seen = %d after 61 s; want %d", got, now)
	}
}

func TestIssueMobileHonoursTheDeviceLimit(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	for i := 0; i < store.MaxMobileDevicesPerUser; i++ {
		if _, err := f.svc.IssueMobile(ctx, f.uid, "p", "android", ""); err != nil {
			t.Fatalf("phone %d: %v", i, err)
		}
	}
	if _, err := f.svc.IssueMobile(ctx, f.uid, "p", "android", ""); !errors.Is(err, store.ErrMobileDeviceLimit) {
		t.Fatalf("err = %v; want store.ErrMobileDeviceLimit", err)
	}
}

func TestBearerToken(t *testing.T) {
	for header, want := range map[string]string{
		"":                     "",
		"Bearer ovp_mob_abc":   "ovp_mob_abc",
		"bearer  ovp_wgt_abc ": "ovp_wgt_abc",
		"Basic dXNlcjpwYXNz":   "",
		"Bearer":               "",
		"Token ovp_mob_abc":    "",
	} {
		req := httptest.NewRequest("GET", "/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		if got := BearerToken(req); got != want {
			t.Errorf("BearerToken(%q) = %q; want %q", header, got, want)
		}
	}
}
