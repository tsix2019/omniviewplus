package api_test

import (
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

func TestAccountLocales(t *testing.T) {
	env := hubtest.New(t)
	for _, l := range []string{"zh-TW", "ja", "zh-CN", "en", ""} {
		r := env.Do(auth.RoleViewer, http.MethodPatch, "/api/v1/me", map[string]any{"locale": l})
		if r.Status != http.StatusOK {
			t.Errorf("locale %q = %d %s", l, r.Status, r.Body)
			continue
		}
		var me struct {
			User struct {
				Locale string `json:"locale"`
			} `json:"user"`
		}
		env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/me", nil).JSON(&me)
		if me.User.Locale != l {
			t.Errorf("after PATCH %q, GET /me says %q", l, me.User.Locale)
		}
	}
	r := env.DoRaw(auth.RoleViewer, http.MethodPatch, "/api/v1/me", map[string]any{"locale": "fr"})
	if r.Status != http.StatusBadRequest || r.ErrorCode() != "bad_request" {
		t.Errorf("fr = %d %s", r.Status, r.Body)
	}
}
