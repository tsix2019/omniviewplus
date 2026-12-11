package attention

import (
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
)

type listResponse struct {
	Items       []Item `json:"items"`
	GeneratedAt int64  `json:"generated_at"`
}

// RegisterRoutes adds GET /api/v1/attention.
func (s *Service) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /api/v1/attention", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		items, at, err := s.Items(r.Context())
		if err != nil {
			return err
		}
		api.WriteJSON(w, http.StatusOK, listResponse{Items: items, GeneratedAt: at})
		return nil
	})
}
