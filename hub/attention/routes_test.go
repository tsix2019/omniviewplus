package attention_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

type listBody struct {
	Items       []attention.Item `json:"items"`
	GeneratedAt int64            `json:"generated_at"`
}

// decode JSON-decodes the response body into T or fails the test.
func decode[T any](t *testing.T, r *hubtest.Response) T {
	t.Helper()
	var v T
	r.JSON(&v)
	return v
}

func nowMS(env *hubtest.Env) int64 { return env.Clock.Now().UnixMilli() }

// newService wires the service with a nil online func, so last_seen decides.
func newService(env *hubtest.Env) *attention.Service {
	return attention.New(env.Store, env.Clock, "1.0.0", nil)
}

func TestAttentionRoute(t *testing.T) {
	env := hubtest.New(t)
	ctx := context.Background()
	id, err := env.Store.CreateDevice(ctx, "edge-1", "", "hash-edge-1", "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	env.Store.TouchDevice(id, nowMS(env)-10*60_000)
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	newService(env).RegisterRoutes(env.Server)

	rec := env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/attention", nil)
	if rec.Status != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Status, rec.Body)
	}
	body := decode[listBody](t, rec)
	if body.GeneratedAt != nowMS(env) {
		t.Errorf("generated_at = %d, want %d", body.GeneratedAt, nowMS(env))
	}
	var found bool
	for _, it := range body.Items {
		if it.Kind == attention.KindAgentOffline && it.DeviceID != nil && *it.DeviceID == id {
			found = true
			if it.Severity != "critical" || it.Title != "edge-1" || it.Link != "/devices/"+strconv.FormatInt(id, 10) {
				t.Errorf("agent_offline item: %+v", it)
			}
		}
	}
	if !found {
		t.Fatalf("no agent_offline item for device %d in %s", id, rec.Body)
	}
}

func TestAttentionRouteEmptyListIsArray(t *testing.T) {
	env := hubtest.New(t)
	newService(env).RegisterRoutes(env.Server)
	rec := env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/attention", nil)
	// A JSON null would decode to a nil slice; the contract requires [].
	if body := decode[listBody](t, rec); rec.Status != http.StatusOK || body.Items == nil || len(body.Items) != 0 {
		t.Fatalf("status = %d, body %s; want an empty items array", rec.Status, rec.Body)
	}
}

func TestAttentionRouteRequiresLogin(t *testing.T) {
	env := hubtest.New(t)
	newService(env).RegisterRoutes(env.Server)
	if rec := env.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/attention", nil); rec.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", rec.Status)
	}
}

// Every logged-in role, including the read-scope token (D3: no more than a
// viewer, and the list holds nothing /alerts does not show a viewer), may read.
func TestAttentionRouteAllRolesCanRead(t *testing.T) {
	env := hubtest.New(t)
	newService(env).RegisterRoutes(env.Server)
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin, hubtest.ReadOnly} {
		if rec := env.Do(role, http.MethodGet, "/api/v1/attention", nil); rec.Status != http.StatusOK {
			t.Errorf("role %s: status = %d, body %s; want 200", role, rec.Status, rec.Body)
		}
	}
}
