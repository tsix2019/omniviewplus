package deep

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type snapshotResponse struct {
	Kind      string          `json:"kind"`
	UpdatedAt int64           `json:"updated_at"`
	Data      json.RawMessage `json:"data"`
}

func (s *Service) getSnapshot(w http.ResponseWriter, r *http.Request) error {
	// device_inventory also holds the hardware and netinfo rows: only the
	// four snapshot kinds are served here.
	kind := r.PathValue("kind")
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
