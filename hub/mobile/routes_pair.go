package mobile

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func init() { routeSets = append(routeSets, (*Service).registerPairRoutes) }

func (s *Service) registerPairRoutes(srv *api.Server) {
	srv.Handle("POST /api/v1/mobile/pair/start", auth.RoleViewer, s.handlePairStart)
	srv.HandlePublic("POST /api/v1/mobile/pair/complete", s.public(s.handlePairComplete))
	srv.HandlePublic("POST /api/v1/mobile/login", s.public(s.handleLogin))
}

type pairStartJSON struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	QR        string `json:"qr"`
	HubURL    string `json:"hub_url"`
}

type userJSON struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type sessionJSON struct {
	Token       string   `json:"token"`
	WidgetToken string   `json:"widget_token"`
	DeviceID    int64    `json:"device_id"`
	User        userJSON `json:"user"`
	Hub         hubJSON  `json:"hub"`
}

func errPasswordChange() error {
	return api.Error(http.StatusForbidden, "password_change_required", "change your password in the web panel first")
}

func errTooManyDevices() error {
	return api.Error(http.StatusConflict, "too_many_devices",
		fmt.Sprintf("a user can have at most %d phones; revoke one in the web panel", store.MaxMobileDevicesPerUser))
}

// errPairUser is the account check's verdict on a missing or disabled
// user; the route answers it like a wrong code.
var errPairUser = errors.New("mobile: pairing user missing or disabled")

// handlePairStart issues a pairing code for the signed-in user. The QR text
// carries the code and its 128-bit key (P4-e); the key appears nowhere else,
// in no audit entry and in no log.
func (s *Service) handlePairStart(w http.ResponseWriter, r *http.Request) error {
	if err := api.RequireSession(r); err != nil {
		return err
	}
	p, _ := auth.FromContext(r.Context())
	code, key, expires, err := s.pair.start(p.UserID)
	if errors.Is(err, errTooManyCodes) {
		return api.Error(http.StatusTooManyRequests, "rate_limited", "too many pairing codes are open; try again in a few minutes")
	}
	if err != nil {
		return err
	}
	hub := s.hubURL(r)
	s.srv.Audit(r, "mobile.pair_start", "user:"+strconv.FormatInt(p.UserID, 10), nil)
	w.Header().Set("Cache-Control", "no-store")
	api.WriteJSON(w, http.StatusOK, pairStartJSON{
		Code:      code,
		ExpiresAt: expires.UnixMilli(),
		QR:        "ovp://pair?u=" + url.QueryEscape(hub) + "&c=" + code + "&k=" + key,
		HubURL:    hub,
	})
	return nil
}

// handlePairComplete exchanges a pairing code for the phone's tokens. With
// the QR key the code is checked by completeQR, which failed manual entries
// cannot void; without it, by complete (manual entry). A request with a key
// never falls back to manual entry.
func (s *Service) handlePairComplete(w http.ResponseWriter, r *http.Request) error {
	if ok, retry := s.completeLimit.allow(api.ClientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.FormatInt(max(1, int64(math.Ceil(retry.Seconds()))), 10))
		return api.Error(http.StatusTooManyRequests, "rate_limited", "too many pairing attempts; try again later")
	}
	var in struct {
		Code       string `json:"code"`
		Key        string `json:"key"`
		Name       string `json:"name"`
		Platform   string `json:"platform"`
		AppVersion string `json:"app_version"`
	}
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	d, err := checkDevice(in.Name, in.Platform, in.AppVersion)
	if err != nil {
		return err
	}
	invalid := api.Error(http.StatusUnauthorized, "invalid_pair_code", "the pairing code is wrong or has expired; create a new one in the web panel")
	// The account checks run before the code is consumed, so a refusal
	// (password change needed, too many phones) does not use it up.
	var u *store.User
	check := func(uid int64) error {
		var err error
		u, err = s.st.UserByID(r.Context(), uid)
		if errors.Is(err, store.ErrNotFound) || (err == nil && u.Disabled) {
			u = &store.User{ID: uid}
			return errPairUser
		}
		if err != nil {
			return err
		}
		if u.MustChangePassword {
			return errPasswordChange()
		}
		devs, err := s.st.ListMobileDevices(r.Context(), uid)
		if err != nil {
			return err
		}
		if len(devs) >= store.MaxMobileDevicesPerUser {
			return errTooManyDevices()
		}
		return nil
	}
	if in.Key != "" {
		_, err = s.pair.completeQR(normalizeCode(in.Code), in.Key, check)
	} else {
		_, err = s.pair.complete(normalizeCode(in.Code), check)
	}
	switch {
	case errors.Is(err, errPairCode):
		s.srv.Audit(r, "mobile.pair_fail", "mobile", map[string]any{"reason": "code"})
		return invalid
	case errors.Is(err, errPairUser):
		s.srv.Audit(r, "mobile.pair_fail", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"reason": "user"})
		return invalid
	case err != nil:
		return err
	}
	return s.issue(w, r, u, d, "mobile.pair")
}

// handleLogin signs a phone in with a password. The check is the web
// login's (api.CheckPasswordSignIn: one failure counter and lockout, the
// same audit entries and OIDC policy); no cookie session is created.
func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		TOTP       string `json:"totp"`
		Name       string `json:"name"`
		Platform   string `json:"platform"`
		AppVersion string `json:"app_version"`
	}
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	d, err := checkDevice(in.Name, in.Platform, in.AppVersion)
	if err != nil {
		return err // before CheckLogin: not a failed sign-in
	}
	u, err := s.srv.CheckPasswordSignIn(r, in.Username, in.Password, in.TOTP)
	if err != nil {
		return err
	}
	if u.MustChangePassword {
		return errPasswordChange()
	}
	return s.issue(w, r, u, d, "mobile.login")
}

// issue creates the phone, audits it and writes the session response.
// Everything that can fail runs before the phone is created, so a failure
// leaves no phone whose tokens nobody holds.
func (s *Service) issue(w http.ResponseWriter, r *http.Request, u *store.User, d deviceInfo, action string) error {
	hub, err := s.hubInfo(r.Context(), u.ID)
	if err != nil {
		return err
	}
	toks, err := s.auth.IssueMobile(r.Context(), u.ID, d.name, d.platform, d.appVersion)
	if errors.Is(err, store.ErrMobileDeviceLimit) {
		return errTooManyDevices()
	}
	if err != nil {
		return err
	}
	s.auditAs(r, u, action, "mobile_device:"+strconv.FormatInt(toks.DeviceID, 10),
		map[string]any{"name": d.name, "platform": d.platform})
	w.Header().Set("Cache-Control", "no-store")
	api.WriteJSON(w, http.StatusOK, sessionJSON{
		Token:       toks.Token,
		WidgetToken: toks.WidgetToken,
		DeviceID:    toks.DeviceID,
		User:        userJSON{ID: u.ID, Username: u.Username, Role: u.Role},
		Hub:         hub,
	})
	return nil
}
