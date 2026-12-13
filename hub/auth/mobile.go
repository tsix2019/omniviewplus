package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	// MobileTokenPrefix starts the token of a paired phone. It acts as the
	// phone's user, like an API token with the write scope.
	MobileTokenPrefix = ingest.PrefixMobile
	// WidgetTokenPrefix starts the read-only token the phone's home screen
	// widgets use. Only GET /api/v1/mobile/summary accepts it.
	WidgetTokenPrefix = ingest.PrefixWidget
)

// MobileTokens are the plaintext tokens of a newly paired phone. They are
// returned once and never stored.
type MobileTokens struct {
	DeviceID    int64
	Token       string
	WidgetToken string
}

// IssueMobile registers a phone for the user and returns its two tokens.
// Only the hashes reach the database. It returns store.ErrMobileDeviceLimit
// when the user has too many phones.
func (s *Service) IssueMobile(ctx context.Context, userID int64, name, platform, appVersion string) (*MobileTokens, error) {
	tok, tokHash := ingest.NewToken(MobileTokenPrefix)
	wgt, wgtHash := ingest.NewToken(WidgetTokenPrefix)
	id, err := s.st.CreateMobileDevice(ctx, userID, name, platform, appVersion, tokHash, wgtHash, s.clk.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	return &MobileTokens{DeviceID: id, Token: tok, WidgetToken: wgt}, nil
}

// AuthenticateMobile resolves a phone token (ovp_mob_) or a widget token
// (ovp_wgt_) and returns the caller and the phone. A widget token yields a
// read-only principal. Revoked phones and disabled users get
// ErrUnauthenticated.
func (s *Service) AuthenticateMobile(ctx context.Context, plain string) (*Authenticated, *store.MobileDevice, error) {
	lookup := s.st.MobileDeviceByTokenHash
	widget := false
	switch {
	case strings.HasPrefix(plain, MobileTokenPrefix):
	case strings.HasPrefix(plain, WidgetTokenPrefix):
		lookup, widget = s.st.MobileDeviceByWidgetTokenHash, true
	default:
		return nil, nil, ErrUnauthenticated
	}
	dev, err := lookup(ctx, ingest.HashToken(plain))
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, nil, err
	}
	u, err := s.st.UserByID(ctx, dev.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, nil, err
	}
	if u.Disabled {
		return nil, nil, ErrUnauthenticated
	}
	now := s.clk.Now()
	if now.Sub(time.UnixMilli(dev.LastSeen)) >= tokenTouchEvery {
		if err := s.st.TouchMobileDevice(ctx, dev.ID, now.UnixMilli()); err == nil {
			dev.LastSeen = now.UnixMilli()
		}
	}
	p := s.principalOf(u)
	p.ViaToken = true
	p.ReadOnly = widget
	return &Authenticated{Principal: p, User: u}, dev, nil
}

// BearerToken returns the token of an "Authorization: Bearer <token>"
// header, or "" when there is none.
func BearerToken(r *http.Request) string {
	scheme, tok, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(tok)
}
