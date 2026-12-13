package mobile

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func init() { routeSets = append(routeSets, (*Service).registerDeviceRoutes) }

func (s *Service) registerDeviceRoutes(srv *api.Server) {
	srv.Handle("PUT /api/v1/mobile/push", auth.RoleViewer, s.handlePush)
	srv.Handle("DELETE /api/v1/mobile/self", auth.RoleViewer, s.handleSignOut)
	srv.Handle("GET /api/v1/me/mobile-devices", auth.RoleViewer, s.handleListMine)
	srv.Handle("DELETE /api/v1/me/mobile-devices/{id}", auth.RoleViewer, s.handleRevoke)
	srv.Handle("GET /api/v1/users/{id}/mobile-devices", auth.RoleAdmin, s.handleListUsers)
	srv.Handle("DELETE /api/v1/users/{id}/mobile-devices/{device_id}", auth.RoleAdmin, s.handleRevokeUsers)
}

const maxFCMTokenLen = 4096

var (
	apnsTokenRe = regexp.MustCompile(`^[0-9a-fA-F]{32,200}$`)
	// Go's regexp caps a repeat count at 1000, so the FCM token's length
	// (1 to maxFCMTokenLen) is checked apart from its characters.
	fcmTokenRe = regexp.MustCompile(`^[!-~]+$`)
)

func errNotFound() error { return api.Error(http.StatusNotFound, "not_found", "not found") }

// pathID reads a numeric path wildcard by the one rule for ids (api.ParseID).
func pathID(r *http.Request, name string) (int64, error) {
	id, ok := api.ParseID(r.PathValue(name))
	if !ok {
		return 0, errNotFound()
	}
	return id, nil
}

func deviceTarget(id int64) string { return "mobile_device:" + strconv.FormatInt(id, 10) }

// callingPhone returns the phone whose ovp_mob_ token authenticated r. Any
// other credential (API token, cookie session) gets 403
// mobile_token_required; widget tokens never get this far, as the generic
// authentication does not accept them.
func (s *Service) callingPhone(r *http.Request) (*store.MobileDevice, error) {
	tok := auth.BearerToken(r)
	if !strings.HasPrefix(tok, auth.MobileTokenPrefix) {
		return nil, api.Error(http.StatusForbidden, "mobile_token_required", "this route is for the phone app; send its ovp_mob_ token")
	}
	_, dev, err := s.auth.AuthenticateMobile(r.Context(), tok)
	if errors.Is(err, auth.ErrUnauthenticated) { // revoked a moment ago
		return nil, api.Error(http.StatusUnauthorized, "unauthorized", "sign in or send a valid API token")
	}
	return dev, err
}

// callerPhoneID is the id of the phone whose token made the request, or 0
// for any other credential.
func (s *Service) callerPhoneID(r *http.Request) int64 {
	tok := auth.BearerToken(r)
	if !strings.HasPrefix(tok, auth.MobileTokenPrefix) {
		return 0
	}
	if _, dev, err := s.auth.AuthenticateMobile(r.Context(), tok); err == nil {
		return dev.ID
	}
	return 0
}

type pushStatusJSON struct {
	Registered    bool `json:"registered"`
	PushAvailable bool `json:"push_available"`
}

// handlePush stores the calling phone's push registration. The push token
// is kept in plain text (the hub hands it to the relay), so it appears in no
// response, audit entry or log.
func (s *Service) handlePush(w http.ResponseWriter, r *http.Request) error {
	dev, err := s.callingPhone(r)
	if err != nil {
		return err
	}
	var in struct {
		Provider    string `json:"provider"`
		Token       string `json:"token"`
		Env         string `json:"env"`
		MinSeverity string `json:"min_severity"`
		Privacy     string `json:"privacy"`
	}
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	p := store.MobilePush{MinSeverity: in.MinSeverity, Privacy: in.Privacy}
	switch in.MinSeverity {
	case "info", "warning", "critical":
	default:
		return badRequest(`min_severity must be "info", "warning" or "critical"`)
	}
	if in.Privacy != "full" && in.Privacy != "generic" {
		return badRequest(`privacy must be "full" or "generic"`)
	}
	if in.Token != "" {
		switch in.Provider {
		case "apns":
			if !apnsTokenRe.MatchString(in.Token) {
				return badRequest("an APNs device token is 32 to 200 hexadecimal characters")
			}
			if in.Env != "production" && in.Env != "sandbox" {
				return badRequest(`env must be "production" or "sandbox" for apns`)
			}
			p.Provider, p.Token, p.Env = "apns", strings.ToLower(in.Token), in.Env
		case "fcm":
			if len(in.Token) > maxFCMTokenLen || !fcmTokenRe.MatchString(in.Token) {
				return badRequest("an FCM registration token is 1 to 4096 printable characters without spaces")
			}
			p.Provider, p.Token = "fcm", in.Token
		default:
			return badRequest(`provider must be "apns" or "fcm"`)
		}
	}
	if err := s.st.SetMobilePush(r.Context(), dev.ID, p); err != nil {
		return err
	}
	s.srv.Audit(r, "mobile.push", deviceTarget(dev.ID), map[string]any{
		"registered": p.Token != "", "provider": p.Provider, "min_severity": p.MinSeverity, "privacy": p.Privacy,
	})
	hub, err := s.hubInfo(r.Context(), dev.UserID)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, pushStatusJSON{Registered: p.Token != "", PushAvailable: hub.PushAvailable})
	return nil
}

// handleSignOut removes the calling phone, which revokes its phone and
// widget tokens at once.
func (s *Service) handleSignOut(w http.ResponseWriter, r *http.Request) error {
	dev, err := s.callingPhone(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteMobileDevice(r.Context(), dev.UserID, dev.ID); err != nil {
		return err
	}
	s.srv.Audit(r, "mobile.sign_out", deviceTarget(dev.ID), map[string]any{"name": dev.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type mobileDeviceJSON struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Platform        string `json:"platform"`
	AppVersion      string `json:"app_version"`
	LastSeen        int64  `json:"last_seen"`
	CreatedAt       int64  `json:"created_at"`
	PushEnabled     bool   `json:"push_enabled"`
	PushProvider    string `json:"push_provider"`
	PushMinSeverity string `json:"push_min_severity"`
	PushPrivacy     string `json:"push_privacy"`
	Current         bool   `json:"current"`
}

type mobileDeviceList struct {
	Items      []mobileDeviceJSON `json:"items"`
	NextCursor *string            `json:"next_cursor"`
}

// writeDeviceList answers with the user's phones, oldest first, marking the
// one that made the request. The push token itself is never included.
func (s *Service) writeDeviceList(w http.ResponseWriter, r *http.Request, userID int64) error {
	devs, err := s.st.ListMobileDevices(r.Context(), userID)
	if err != nil {
		return err
	}
	current := s.callerPhoneID(r)
	out := mobileDeviceList{Items: []mobileDeviceJSON{}}
	for _, d := range devs {
		out.Items = append(out.Items, mobileDeviceJSON{
			ID: d.ID, Name: d.Name, Platform: d.Platform, AppVersion: d.AppVersion,
			LastSeen: d.LastSeen, CreatedAt: d.CreatedAt,
			PushEnabled: d.PushToken != "", PushProvider: d.PushProvider,
			PushMinSeverity: d.PushMinSeverity, PushPrivacy: d.PushPrivacy,
			Current: current != 0 && d.ID == current,
		})
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleListMine(w http.ResponseWriter, r *http.Request) error {
	p, _ := auth.FromContext(r.Context())
	return s.writeDeviceList(w, r, p.UserID)
}

// handleRevoke removes one of the caller's phones. Like every route that
// manages credentials it needs a cookie session; another user's phone is
// reported as missing.
func (s *Service) handleRevoke(w http.ResponseWriter, r *http.Request) error {
	if err := api.RequireSession(r); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	p, _ := auth.FromContext(r.Context())
	if err := s.st.DeleteMobileDevice(r.Context(), p.UserID, id); err != nil {
		return err // store.ErrNotFound renders as 404
	}
	s.srv.Audit(r, "mobile.revoke", deviceTarget(id), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleListUsers lists any user's phones for an administrator.
func (s *Service) handleListUsers(w http.ResponseWriter, r *http.Request) error {
	uid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if _, err := s.st.UserByID(r.Context(), uid); err != nil {
		return err // store.ErrNotFound renders as 404
	}
	return s.writeDeviceList(w, r, uid)
}

// handleRevokeUsers lets an administrator remove any user's phone. It needs
// a cookie session, as the owner's revoke does; the phone must belong to the
// user in the path.
func (s *Service) handleRevokeUsers(w http.ResponseWriter, r *http.Request) error {
	if err := api.RequireSession(r); err != nil {
		return err
	}
	uid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	id, err := pathID(r, "device_id")
	if err != nil {
		return err
	}
	if err := s.st.DeleteMobileDevice(r.Context(), uid, id); err != nil {
		return err
	}
	s.srv.Audit(r, "mobile.revoke", deviceTarget(id), map[string]any{"user_id": uid})
	w.WriteHeader(http.StatusNoContent)
	return nil
}
