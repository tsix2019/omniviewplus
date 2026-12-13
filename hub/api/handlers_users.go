package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func init() { registrars = append(registrars, (*Server).registerUserRoutes) }

func (s *Server) registerUserRoutes() {
	s.Handle("GET /api/v1/users", auth.RoleAdmin, s.handleListUsers)
	s.Handle("POST /api/v1/users", auth.RoleAdmin, s.handleCreateUser)
	s.Handle("PATCH /api/v1/users/{id}", auth.RoleAdmin, s.handlePatchUser)
	s.Handle("DELETE /api/v1/users/{id}", auth.RoleAdmin, s.handleDeleteUser)
	s.Handle("GET /api/v1/audit", auth.RoleAdmin, s.handleListAudit)
}

func userTarget(id int64) string { return "user:" + strconv.FormatInt(id, 10) }

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := s.d.Store.ListUsers(r.Context())
	if err != nil {
		return err
	}
	items := make([]userJSON, 0, len(users))
	for i := range users {
		items = append(items, toUserJSON(&users[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkUsername(req.Username); err != nil {
		return err
	}
	if !auth.Role(req.Role).Valid() {
		return badRequest(`role must be "viewer", "operator" or "admin"`)
	}
	hash, err := s.auth.Hash(req.Password)
	if err != nil {
		return passwordError(err)
	}
	// The administrator chose this password, so the user must replace it.
	id, err := s.d.Store.CreateUser(r.Context(), req.Username, hash, req.Role, true, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err // store.ErrConflict becomes 409 conflict
	}
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	s.Audit(r, "user.create", userTarget(id), map[string]any{"username": req.Username, "role": req.Role})
	WriteJSON(w, http.StatusCreated, toUserJSON(u))
	return nil
}

// isOnlyActiveAdmin is a fast read-only pre-check; the store's transactional
// guard is the authority and also returns store.ErrLastAdmin.
// It reports whether u is the last enabled administrator.
func (s *Server) isOnlyActiveAdmin(r *http.Request, u *store.User) (bool, error) {
	if u.Role != string(auth.RoleAdmin) || u.Disabled {
		return false, nil
	}
	n, err := s.d.Store.CountActiveAdmins(r.Context())
	return n <= 1, err
}

func (s *Server) handlePatchUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req struct {
		Role     *string `json:"role"`
		Disabled *bool   `json:"disabled"`
		Password *string `json:"password"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Role == nil && req.Disabled == nil && req.Password == nil {
		return badRequest("nothing to change: send role, disabled or password")
	}
	if req.Role != nil && !auth.Role(*req.Role).Valid() {
		return badRequest(`role must be "viewer", "operator" or "admin"`)
	}
	if req.Password != nil {
		if err := passwordError(auth.ValidatePassword(*req.Password)); err != nil {
			return err
		}
	}
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	demotes := req.Role != nil && *req.Role != string(auth.RoleAdmin)
	disables := req.Disabled != nil && *req.Disabled
	if demotes || disables {
		last, err := s.isOnlyActiveAdmin(r, u)
		if err != nil {
			return err
		}
		if last {
			return store.ErrLastAdmin
		}
	}

	changed := map[string]any{}
	if req.Role != nil || req.Disabled != nil {
		if err := s.d.Store.UpdateUserAdmin(r.Context(), id, req.Role, req.Disabled); err != nil {
			return err
		}
		if req.Role != nil {
			changed["role"] = *req.Role
		}
		if req.Disabled != nil {
			changed["disabled"] = *req.Disabled
		}
		if disables {
			if err := s.d.Store.DeleteUserSessions(r.Context(), id, ""); err != nil {
				return err
			}
		}
	}
	if req.Password != nil {
		if err := s.auth.SetPassword(r.Context(), id, *req.Password, true); err != nil {
			return passwordError(err)
		}
		// Like "ovp-hub user reset-password": the user can sign in with
		// the new password at once. The per-address lock stays.
		s.auth.LiftLockout(r.Context(), u.Username)
		changed["password"] = "reset"
		if u.Role == string(auth.RoleAdmin) {
			s.fireSecurity("Administrator password was reset",
				"Account: "+u.Username+"\nReset by: "+principal(r).Username)
		}
	}
	s.Audit(r, "user.update", userTarget(id), changed)
	u, err = s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toUserJSON(u))
	return nil
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if id == principal(r).UserID {
		return Error(http.StatusConflict, "cannot_delete_self", "you cannot delete your own account")
	}
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	last, err := s.isOnlyActiveAdmin(r, u)
	if err != nil {
		return err
	}
	if last {
		return store.ErrLastAdmin
	}
	edited, disabled, err := s.d.Store.DeleteUserEditingChannels(r.Context(), id, notify.AppType, s.forgetAppUser(id))
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteSetting(r.Context(), "totp_recovery:"+strconv.FormatInt(id, 10)); err != nil {
		return err
	}
	detail := map[string]any{"username": u.Username}
	if len(edited) > 0 {
		detail["app_channels_edited"] = edited
	}
	if len(disabled) > 0 {
		detail["app_channels_disabled"] = disabled
	}
	s.Audit(r, "user.delete", userTarget(id), detail)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// forgetAppUser removes a deleted user's id from an app channel's user_ids
// (M7): SQLite gives the id to the next new user, who would otherwise get
// the channel's pushes. A channel that named only this user is disabled
// rather than left with an empty list, which means every user. A config
// that cannot be opened or read is left alone: it cannot be sent either.
func (s *Server) forgetAppUser(id int64) func(store.Channel) (*store.ChannelEdit, error) {
	return func(c store.Channel) (*store.ChannelEdit, error) {
		raw, err := s.d.Secret.Unseal(c.ConfigEnc)
		if err != nil {
			return nil, nil
		}
		out, changed, empty, err := notify.AppConfigWithoutUser(raw, id)
		if err != nil || !changed {
			return nil, nil
		}
		enc, err := s.d.Secret.Seal(out)
		if err != nil {
			return nil, err
		}
		return &store.ChannelEdit{ConfigEnc: enc, Disable: empty}, nil
	}
}

// auditJSON is the AuditEntry schema.
type auditJSON struct {
	ID       int64           `json:"id"`
	At       int64           `json:"at"`
	UserID   *int64          `json:"user_id"`
	Username string          `json:"username"`
	IP       string          `json:"ip"`
	Action   string          `json:"action"`
	Target   string          `json:"target"`
	Detail   json.RawMessage `json:"detail"`
}

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) error {
	limit, cursor, err := pageParams(r)
	if err != nil {
		return err
	}
	var before int64
	if cursor != "" {
		if before, err = strconv.ParseInt(cursor, 10, 64); err != nil || before <= 0 {
			return badRequest("invalid cursor")
		}
	}
	// One extra row tells whether another page exists.
	entries, err := s.d.Store.ListAudit(r.Context(), before, limit+1)
	if err != nil {
		return err
	}
	out := list[auditJSON]{Items: make([]auditJSON, 0, limit)}
	if len(entries) > limit {
		entries = entries[:limit]
		next := strconv.FormatInt(entries[limit-1].ID, 10)
		out.NextCursor = &next
	}
	for _, e := range entries {
		detail := json.RawMessage(e.Detail)
		if !json.Valid(detail) || len(detail) == 0 || detail[0] != '{' {
			detail = json.RawMessage("{}")
		}
		out.Items = append(out.Items, auditJSON{ID: e.ID, At: e.At, UserID: e.UserID, Username: e.Username, IP: e.IP, Action: e.Action, Target: e.Target, Detail: detail})
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}
