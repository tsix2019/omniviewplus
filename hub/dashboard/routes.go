package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// MaxPerOwner is how many dashboards one user may own.
const MaxPerOwner = 50

const maxName = 80

type handler struct {
	srv *api.Server
	st  *store.Store
	clk clock.Clock
}

// RegisterRoutes adds GET/POST /api/v1/dashboards and GET/PUT/DELETE
// /api/v1/dashboards/{id}. Every signed-in user may
// create dashboards, so the minimum role is viewer throughout; ownership
// is checked per dashboard.
func RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock) {
	h := &handler{srv: srv, st: st, clk: clk}
	srv.Handle("GET /api/v1/dashboards", auth.RoleViewer, h.list)
	srv.Handle("POST /api/v1/dashboards", auth.RoleViewer, h.create)
	srv.Handle("GET /api/v1/dashboards/{id}", auth.RoleViewer, h.get)
	srv.Handle("PUT /api/v1/dashboards/{id}", auth.RoleViewer, h.update)
	srv.Handle("DELETE /api/v1/dashboards/{id}", auth.RoleViewer, h.delete)
}

type dashboardJSON struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	OwnerID   int64           `json:"owner_id"`
	OwnerName string          `json:"owner_name"`
	Shared    bool            `json:"shared"`
	CanEdit   bool            `json:"can_edit"`
	Layout    json.RawMessage `json:"layout"`
	CreatedAt int64           `json:"created_at"`
	UpdatedAt int64           `json:"updated_at"`
}

// listJSON is the list envelope. The list is not paginated, so NextCursor
// stays nil and encodes as "next_cursor": null (phase-1 spec 19.3).
type listJSON struct {
	Items      []dashboardJSON `json:"items"`
	NextCursor *string         `json:"next_cursor"`
}

type inputJSON struct {
	Name   string          `json:"name"`
	Shared bool            `json:"shared"`
	Layout json.RawMessage `json:"layout"`
}

// fullAdmin reports whether p sees and may change every dashboard. A
// read-scope token gets no more than a viewer (decision D3), so an admin's
// read token sees only the admin's own and the shared dashboards.
func fullAdmin(p *auth.Principal) bool {
	return p.Role == auth.RoleAdmin && !p.ReadOnly
}

// canSee: the owner, a full admin, or anyone for a shared dashboard.
func canSee(p *auth.Principal, d *store.Dashboard) bool {
	return d.Shared || d.OwnerID == p.UserID || fullAdmin(p)
}

// canEdit: the owner or a full admin. A read-scope token edits nothing;
// the server refuses its writes before any handler runs.
func canEdit(p *auth.Principal, d *store.Dashboard) bool {
	return !p.ReadOnly && (d.OwnerID == p.UserID || fullAdmin(p))
}

func toJSON(d *store.Dashboard, p *auth.Principal) dashboardJSON {
	return dashboardJSON{
		ID: d.ID, Name: d.Name, OwnerID: d.OwnerID, OwnerName: d.OwnerName, Shared: d.Shared,
		CanEdit: canEdit(p, d), Layout: json.RawMessage(d.Layout), CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

var errNotFound = api.Error(http.StatusNotFound, "not_found", "dashboard not found")

func principal(r *http.Request) (*auth.Principal, error) {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		return nil, api.Error(http.StatusUnauthorized, "unauthorized", "authentication required")
	}
	return p, nil
}

// decode reads and validates a request body, returning the cleaned name
// and the canonical layout. The name loses bidi and control characters
// (decision D2) and surrounding spaces before its length is checked.
func decode(r *http.Request) (name string, shared bool, layout string, err error) {
	var in inputJSON
	if err := api.DecodeJSON(r, &in); err != nil {
		return "", false, "", err
	}
	name = strings.TrimSpace(display.Clean(in.Name, 4*maxName))
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
		return "", false, "", api.Error(http.StatusBadRequest, "bad_request", fmt.Sprintf("name: need 1 to %d characters", maxName))
	}
	layout, err = Normalize(in.Layout)
	if err != nil {
		return "", false, "", api.Error(http.StatusBadRequest, "bad_request", err.Error())
	}
	return name, in.Shared, layout, nil
}

// visible loads the dashboard named in the path and hides it (404) from
// callers who may not see it, with the same answer as a missing id, so its
// existence does not leak. A malformed id is also 404.
func (h *handler) visible(r *http.Request) (*store.Dashboard, *auth.Principal, error) {
	p, err := principal(r)
	if err != nil {
		return nil, nil, err
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, nil, errNotFound
	}
	d, err := h.st.GetDashboard(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, errNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if !canSee(p, d) {
		return nil, nil, errNotFound
	}
	return d, p, nil
}

// editable is visible plus the owner-or-admin check: a dashboard the caller
// sees but may not change is 403. Both run before the body is read, so an
// invalid body on a hidden dashboard is 404, not 400.
func (h *handler) editable(r *http.Request) (*store.Dashboard, *auth.Principal, error) {
	d, p, err := h.visible(r)
	if err != nil {
		return nil, nil, err
	}
	if !canEdit(p, d) {
		return nil, nil, api.Error(http.StatusForbidden, "forbidden", "only the owner or an admin can change this dashboard")
	}
	return d, p, nil
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	ds, err := h.st.ListDashboards(r.Context(), p.UserID, fullAdmin(p))
	if err != nil {
		return err
	}
	out := listJSON{Items: make([]dashboardJSON, 0, len(ds))}
	for i := range ds {
		out.Items = append(out.Items, toJSON(&ds[i], p))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) error {
	d, p, err := h.visible(r)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, toJSON(d, p))
	return nil
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	name, shared, layout, err := decode(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := h.st.CountDashboardsByOwner(ctx, p.UserID)
	if err != nil {
		return err
	}
	if n >= MaxPerOwner {
		return api.Error(http.StatusConflict, "limit_reached", fmt.Sprintf("a user can own at most %d dashboards", MaxPerOwner))
	}
	id, err := h.st.CreateDashboard(ctx, &store.Dashboard{Name: name, OwnerID: p.UserID, Shared: shared, Layout: layout}, h.clk.Now().UnixMilli())
	if err != nil {
		return err
	}
	h.srv.Audit(r, "dashboard.create", strconv.FormatInt(id, 10), map[string]any{"name": name, "shared": shared})
	d, err := h.st.GetDashboard(ctx, id)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusCreated, toJSON(d, p))
	return nil
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) error {
	d, p, err := h.editable(r)
	if err != nil {
		return err
	}
	name, shared, layout, err := decode(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := h.st.UpdateDashboard(ctx, d.ID, name, shared, layout, h.clk.Now().UnixMilli()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errNotFound
		}
		return err
	}
	h.srv.Audit(r, "dashboard.update", strconv.FormatInt(d.ID, 10), map[string]any{"name": name, "shared": shared})
	d, err = h.st.GetDashboard(ctx, d.ID)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, toJSON(d, p))
	return nil
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) error {
	d, _, err := h.editable(r)
	if err != nil {
		return err
	}
	if err := h.st.DeleteDashboard(r.Context(), d.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errNotFound
		}
		return err
	}
	h.srv.Audit(r, "dashboard.delete", strconv.FormatInt(d.ID, 10), map[string]any{"name": d.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}
