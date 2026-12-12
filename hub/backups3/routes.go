package backups3

import (
	"context"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
)

// SettingsReader reads the recorded outcome. *store.Store implements it.
type SettingsReader interface {
	SettingsByPrefix(ctx context.Context, prefix string) (map[string]string, error)
}

type statusView struct {
	Configured   bool   `json:"configured"`
	Endpoint     string `json:"endpoint"`
	Region       string `json:"region"`
	Bucket       string `json:"bucket"`
	Prefix       string `json:"prefix"`
	Keep         int    `json:"keep"`
	LastUploadAt int64  `json:"last_upload_at"`
	LastObject   string `json:"last_object"`
	LastError    string `json:"last_error"`
}

// RegisterRoutes adds GET /api/v1/system/s3 (admin): read-only status of the
// S3 backup. Credentials are never returned, and the endpoint only as scheme
// and host. The configuration comes from the config file and environment;
// there is no route that changes it.
func RegisterRoutes(srv *api.Server, cfg Config, st SettingsReader) {
	srv.Handle("GET /api/v1/system/s3", auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) error {
		kv, err := st.SettingsByPrefix(r.Context(), "backup.s3.")
		if err != nil {
			return err
		}
		at, _ := strconv.ParseInt(kv[KeyLastUploadAt], 10, 64)
		view := statusView{
			Keep:         cfg.Keep,
			LastUploadAt: at,
			LastObject:   kv[KeyLastObject],
			LastError:    kv[KeyLastError],
		}
		// Without endpoint and bucket S3 is off: settings that are set
		// anyway (region, prefix) are not shown.
		if cfg.Enabled() {
			view.Configured = true
			view.Endpoint = config.RedactEndpoint(cfg.Endpoint)
			view.Region = cfg.Region
			view.Bucket = cfg.Bucket
			view.Prefix = normalizePrefix(cfg.Prefix)
		}
		api.WriteJSON(w, http.StatusOK, view)
		return nil
	})
}
