package update

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
)

// RegisterRoutes adds the update routes to the REST API.
func (s *Service) RegisterRoutes(srv *api.Server) {
	srv.Handle("POST /api/v1/system/update-check", auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) error {
		st, err := s.CheckNow(r.Context())
		if errors.Is(err, ErrDisabled) {
			return api.Error(http.StatusConflict, "update_disabled", "update checks are turned off in the hub configuration")
		}
		if err != nil {
			// The underlying error may carry internal detail; keep it out of the response.
			return api.Error(http.StatusBadGateway, "update_check_failed", "could not check GitHub for updates")
		}
		srv.Audit(r, "system.update_check", "system", map[string]any{"latest": st.Latest})
		api.WriteJSON(w, http.StatusOK, st)
		return nil
	})

	srv.Handle("POST /api/v1/devices/{id}/upgrade", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		// Same rule as the REST layer's path ids: positive integers only, else 404.
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			return api.Error(http.StatusNotFound, "not_found", "no such device")
		}
		var req struct {
			Version string `json:"version"`
		}
		if err := api.DecodeJSON(r, &req); err != nil {
			return err
		}
		out, err := s.Upgrade(r.Context(), id, req.Version)
		var op *OpError
		if errors.As(err, &op) {
			return api.Error(op.Status, op.Code, op.Message)
		}
		if err != nil {
			return err
		}
		srv.Audit(r, "device.upgrade", "device:"+strconv.FormatInt(id, 10),
			map[string]any{"from_version": out.FromVersion, "version": out.Version})
		api.WriteJSON(w, http.StatusAccepted, out)
		return nil
	})
}
