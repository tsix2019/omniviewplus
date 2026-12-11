package statuspage

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Invalidator drops cached public views after a change. *Public
// implements it.
type Invalidator interface{ Invalidate() }

type manager struct {
	srv *api.Server
	st  *store.Store
	clk clock.Clock
	inv Invalidator
	// publicHost is the host of the hub's public URL ("" when unset).
	// Agents (/ws/agent), the installer and push probes reach the hub
	// there, so it must never become a status-only custom domain.
	publicHost string
	// beforeWrite, when set (tests only), runs after a page request has
	// been validated and just before the store write.
	beforeWrite func()
}

// RegisterRoutes adds the status page management routes. inv may be nil.
// publicURL is the hub's configured public_url (may be empty).
func RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock, inv Invalidator, publicURL string) {
	newManager(srv, st, clk, inv, publicURL).register()
}

func newManager(srv *api.Server, st *store.Store, clk clock.Clock, inv Invalidator, publicURL string) *manager {
	return &manager{srv: srv, st: st, clk: clk, inv: inv, publicHost: publicURLHost(publicURL)}
}

func (m *manager) register() {
	srv := m.srv
	srv.Handle("GET /api/v1/status-pages", auth.RoleOperator, m.listPages)
	srv.Handle("POST /api/v1/status-pages", auth.RoleOperator, m.createPage)
	srv.Handle("PUT /api/v1/status-pages/{id}", auth.RoleOperator, m.updatePage)
	srv.Handle("DELETE /api/v1/status-pages/{id}", auth.RoleOperator, m.deletePage)
	srv.Handle("GET /api/v1/status-pages/{id}/incidents", auth.RoleOperator, m.listIncidents)
	srv.Handle("POST /api/v1/status-pages/{id}/incidents", auth.RoleOperator, m.createIncident)
	srv.Handle("PUT /api/v1/status-incidents/{id}", auth.RoleOperator, m.updateIncident)
	srv.Handle("DELETE /api/v1/status-incidents/{id}", auth.RoleOperator, m.deleteIncident)
}

type pageJSON struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	Published   bool   `json:"published"`
	Items       []Item `json:"items"`
	Theme       string `json:"theme"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// pageListJSON is not paginated: NextCursor stays nil and encodes as
// "next_cursor": null, like every unpaginated list (phase-1 spec 19.3).
type pageListJSON struct {
	Items      []pageJSON `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}

type incidentJSON struct {
	ID        int64  `json:"id"`
	PageID    int64  `json:"page_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type incidentListJSON struct {
	Items      []incidentJSON `json:"items"`
	NextCursor *string        `json:"next_cursor"` // null on the last page
}

// decodeItems parses the items JSON text of a stored page.
func decodeItems(p *store.StatusPage) ([]Item, error) {
	items := []Item{}
	if err := json.Unmarshal([]byte(p.Items), &items); err != nil {
		return nil, fmt.Errorf("statuspage: decode items of page %d: %w", p.ID, err)
	}
	if items == nil {
		items = []Item{}
	}
	return items, nil
}

func toPageJSON(p *store.StatusPage) (pageJSON, error) {
	items, err := decodeItems(p)
	if err != nil {
		return pageJSON{}, err
	}
	return pageJSON{
		ID: p.ID, Slug: p.Slug, Title: p.Title, Description: p.Description, Domain: p.Domain,
		Published: p.Published, Items: items, Theme: p.Theme, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}, nil
}

func toIncidentJSON(in *store.StatusIncident) incidentJSON {
	return incidentJSON{
		ID: in.ID, PageID: in.PageID, Title: in.Title, Status: in.Status, Body: in.Body,
		CreatedAt: in.CreatedAt, UpdatedAt: in.UpdatedAt,
	}
}

func badRequest(msg string) error { return api.Error(http.StatusBadRequest, "bad_request", msg) }

func notFound(what string) error {
	return api.Error(http.StatusNotFound, "not_found", what+" not found")
}

func pathID(r *http.Request, what string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, notFound(what)
	}
	return id, nil
}

func (m *manager) invalidate() {
	if m.inv != nil {
		m.inv.Invalidate()
	}
}

// readPage decodes and validates a page body into a store row (without
// id and timestamps). That referenced devices and probes exist is checked
// by the store inside the write transaction (CreateStatusPageWithin,
// UpdateStatusPageChecked): a delete committing between a check here and
// the write could otherwise leave an item on a freed id (D19).
func (m *manager) readPage(r *http.Request) (*store.StatusPage, error) {
	var in PageInput
	if err := api.DecodeJSON(r, &in); err != nil {
		return nil, err
	}
	if err := in.Normalize(); err != nil {
		return nil, badRequest(err.Error())
	}
	if in.Domain != "" {
		// Binding the host the operator is using right now would turn the
		// panel itself into a status-page-only host and lock them out.
		if in.Domain == hostOnly(r.Host) {
			return nil, badRequest("domain: must differ from the host name used to reach the panel")
		}
		// Binding the public_url host would cut off every agent, the
		// installer and push probes, which all use that host.
		if in.Domain == m.publicHost {
			return nil, badRequest("domain: must differ from the host of the hub's public URL")
		}
	}
	items, err := json.Marshal(in.Items)
	if err != nil {
		return nil, err
	}
	return &store.StatusPage{
		Slug: in.Slug, Title: in.Title, Description: in.Description, Domain: in.Domain,
		Published: in.Published, Items: string(items), Theme: in.Theme,
	}, nil
}

// conflict maps store errors of page writes and reads to API errors.
func conflict(err error) error {
	var missing *store.StatusItemMissingError
	switch {
	case errors.As(err, &missing):
		return badRequest(fmt.Sprintf("items[%d]: %s %d does not exist", missing.Index, missing.Type, missing.ID))
	case errors.Is(err, store.ErrStatusPageLimit):
		return api.Error(http.StatusConflict, "limit_reached", fmt.Sprintf("at most %d status pages", MaxPages))
	case errors.Is(err, store.ErrStatusSlugTaken):
		return api.Error(http.StatusConflict, "conflict", "slug is already in use")
	case errors.Is(err, store.ErrStatusDomainTaken):
		return api.Error(http.StatusConflict, "conflict", "domain is already bound to another status page")
	case errors.Is(err, store.ErrNotFound):
		return notFound("status page")
	}
	return err
}

func (m *manager) writePage(w http.ResponseWriter, r *http.Request, status int, id int64) error {
	p, err := m.st.GetStatusPage(r.Context(), id)
	if err != nil {
		return conflict(err)
	}
	out, err := toPageJSON(p)
	if err != nil {
		return err
	}
	api.WriteJSON(w, status, out)
	return nil
}

func (m *manager) listPages(w http.ResponseWriter, r *http.Request) error {
	pages, err := m.st.ListStatusPages(r.Context())
	if err != nil {
		return err
	}
	out := pageListJSON{Items: make([]pageJSON, 0, len(pages))}
	for i := range pages {
		pj, err := toPageJSON(&pages[i])
		if err != nil {
			return err
		}
		out.Items = append(out.Items, pj)
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (m *manager) createPage(w http.ResponseWriter, r *http.Request) error {
	p, err := m.readPage(r)
	if err != nil {
		return err
	}
	if m.beforeWrite != nil {
		m.beforeWrite()
	}
	id, err := m.st.CreateStatusPageWithin(r.Context(), p, MaxPages, m.clk.Now().UnixMilli())
	if err != nil {
		return conflict(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_page.create", strconv.FormatInt(id, 10),
		map[string]any{"slug": p.Slug, "published": p.Published, "domain": p.Domain})
	return m.writePage(w, r, http.StatusCreated, id)
}

func (m *manager) updatePage(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	p, err := m.readPage(r)
	if err != nil {
		return err
	}
	p.ID = id
	if m.beforeWrite != nil {
		m.beforeWrite()
	}
	if err := m.st.UpdateStatusPageChecked(r.Context(), p, m.clk.Now().UnixMilli()); err != nil {
		return conflict(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_page.update", strconv.FormatInt(id, 10),
		map[string]any{"slug": p.Slug, "published": p.Published, "domain": p.Domain})
	return m.writePage(w, r, http.StatusOK, id)
}

func (m *manager) deletePage(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	if err := m.st.DeleteStatusPage(r.Context(), id); err != nil {
		return conflict(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_page.delete", strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func readIncident(r *http.Request) (*IncidentInput, error) {
	var in IncidentInput
	if err := api.DecodeJSON(r, &in); err != nil {
		return nil, err
	}
	if err := in.Normalize(); err != nil {
		return nil, badRequest(err.Error())
	}
	return &in, nil
}

func incidentError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return notFound("status incident")
	}
	return err
}

func (m *manager) listIncidents(w http.ResponseWriter, r *http.Request) error {
	pageID, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	q := r.URL.Query()
	limit := 50
	if s := q.Get("limit"); s != "" {
		limit, err = strconv.Atoi(s)
		if err != nil || limit < 1 || limit > 200 {
			return badRequest("limit: must be between 1 and 200")
		}
	}
	var before int64
	if s := q.Get("cursor"); s != "" {
		before, err = strconv.ParseInt(s, 10, 64)
		if err != nil || before < 1 {
			return badRequest("cursor: invalid")
		}
	}
	ctx := r.Context()
	if _, err := m.st.GetStatusPage(ctx, pageID); err != nil {
		return conflict(err)
	}
	// Fetch one extra row to learn whether another page follows.
	rows, err := m.st.ListStatusIncidents(ctx, pageID, before, limit+1)
	if err != nil {
		return err
	}
	out := incidentListJSON{Items: make([]incidentJSON, 0, limit)}
	if len(rows) > limit {
		rows = rows[:limit]
		next := strconv.FormatInt(rows[limit-1].ID, 10)
		out.NextCursor = &next
	}
	for i := range rows {
		out.Items = append(out.Items, toIncidentJSON(&rows[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (m *manager) createIncident(w http.ResponseWriter, r *http.Request) error {
	pageID, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	in, err := readIncident(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	id, err := m.st.CreateStatusIncident(ctx,
		&store.StatusIncident{PageID: pageID, Title: in.Title, Status: in.Status, Body: in.Body}, m.clk.Now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		return notFound("status page")
	}
	if err != nil {
		return err
	}
	m.invalidate()
	m.srv.Audit(r, "status_incident.create", strconv.FormatInt(id, 10), map[string]any{"page_id": pageID, "status": in.Status})
	row, err := m.st.GetStatusIncident(ctx, id)
	if err != nil {
		return incidentError(err)
	}
	api.WriteJSON(w, http.StatusCreated, toIncidentJSON(row))
	return nil
}

func (m *manager) updateIncident(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status incident")
	if err != nil {
		return err
	}
	in, err := readIncident(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = m.st.UpdateStatusIncident(ctx,
		&store.StatusIncident{ID: id, Title: in.Title, Status: in.Status, Body: in.Body}, m.clk.Now().UnixMilli())
	if err != nil {
		return incidentError(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_incident.update", strconv.FormatInt(id, 10), map[string]any{"status": in.Status})
	row, err := m.st.GetStatusIncident(ctx, id)
	if err != nil {
		return incidentError(err)
	}
	api.WriteJSON(w, http.StatusOK, toIncidentJSON(row))
	return nil
}

func (m *manager) deleteIncident(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status incident")
	if err != nil {
		return err
	}
	if err := m.st.DeleteStatusIncident(r.Context(), id); err != nil {
		return incidentError(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_incident.delete", strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
