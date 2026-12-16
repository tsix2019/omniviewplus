package deep

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type snapshotResponse struct {
	Kind      string          `json:"kind"`
	UpdatedAt int64           `json:"updated_at"`
	Data      json.RawMessage `json:"data"`
}

func (s *Service) getSnapshot(w http.ResponseWriter, r *http.Request) error {
	// device_inventory also holds the hardware and netinfo rows: only the
	// four snapshot kinds are served here. The per-client "clients" snapshot
	// (phase 5) is private: it is refused for every role, before the device
	// is looked up, and served only by the operator-only clients endpoints.
	kind := r.PathValue("kind")
	if kind == capability.KindClients {
		return api.Error(http.StatusBadRequest, "bad_request", "client data is served by GET /api/v1/devices/{id}/clients (operators and above)")
	}
	if !validate.SnapshotKind(kind) {
		return api.Error(http.StatusBadRequest, "bad_request", "kind must be one of containers, smart, pools, services")
	}
	id, err := s.deviceID(r)
	if err != nil {
		return err
	}
	data, at, err := s.st.GetSnapshot(r.Context(), id, kind)
	if errors.Is(err, store.ErrNotFound) {
		return api.Error(http.StatusNotFound, "snapshot_not_found", "the device has not reported this snapshot")
	}
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, snapshotResponse{Kind: kind, UpdatedAt: at, Data: data})
	return nil
}
