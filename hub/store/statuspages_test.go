package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestStatusPageCRUD(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()

	p := &StatusPage{Slug: "main", Title: "Main", Description: "d", Domain: "status.example.test",
		Published: true, Items: `[{"type":"heading","id":0,"name":"Core"}]`, Theme: "dark"}
	id, err := st.CreateStatusPage(ctx, p, 1000)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetStatusPage(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	want := StatusPage{ID: id, Slug: "main", Title: "Main", Description: "d", Domain: "status.example.test",
		Published: true, Items: `[{"type":"heading","id":0,"name":"Core"}]`, Theme: "dark", CreatedAt: 1000, UpdatedAt: 1000}
	if *got != want {
		t.Fatalf("got %+v, want %+v", *got, want)
	}
	bySlug, err := st.StatusPageBySlug(ctx, "main")
	if err != nil || bySlug.ID != id {
		t.Fatalf("by slug: %+v, %v", bySlug, err)
	}

	got.Title, got.Published, got.Domain = "Renamed", false, ""
	if err := st.UpdateStatusPage(ctx, got, 2000); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ = st.GetStatusPage(ctx, id)
	if got.Title != "Renamed" || got.Published || got.Domain != "" || got.CreatedAt != 1000 || got.UpdatedAt != 2000 {
		t.Fatalf("after update: %+v", *got)
	}

	if err := st.DeleteStatusPage(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetStatusPage(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if _, err := st.StatusPageBySlug(ctx, "main"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("by slug after delete: %v", err)
	}
	if err := st.DeleteStatusPage(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if err := st.UpdateStatusPage(ctx, got, 3000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
}

func TestStatusPageConflicts(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()

	a, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "A", Domain: "a.example.test", Items: "[]", Theme: "auto"}, 1)
	if err != nil {
		t.Fatalf("create a: %v", err)
	}
	// Two pages without a domain do not conflict with each other.
	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "b", Title: "B", Items: "[]", Theme: "auto"}, 1); err != nil {
		t.Fatalf("create b: %v", err)
	}
	c, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "c", Title: "C", Items: "[]", Theme: "auto"}, 1)
	if err != nil {
		t.Fatalf("create c: %v", err)
	}

	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "X", Items: "[]", Theme: "auto"}, 1); !errors.Is(err, ErrStatusSlugTaken) {
		t.Fatalf("duplicate slug: err = %v", err)
	}
	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "d", Title: "X", Domain: "a.example.test", Items: "[]", Theme: "auto"}, 1); !errors.Is(err, ErrStatusDomainTaken) {
		t.Fatalf("duplicate domain: err = %v", err)
	}
	pc, _ := st.GetStatusPage(ctx, c)
	pc.Slug = "a"
	if err := st.UpdateStatusPage(ctx, pc, 2); !errors.Is(err, ErrStatusSlugTaken) {
		t.Fatalf("update to taken slug: err = %v", err)
	}
	pc.Slug, pc.Domain = "c", "a.example.test"
	if err := st.UpdateStatusPage(ctx, pc, 2); !errors.Is(err, ErrStatusDomainTaken) {
		t.Fatalf("update to taken domain: err = %v", err)
	}
	// Saving a page with its own slug and domain is not a conflict.
	pa, _ := st.GetStatusPage(ctx, a)
	if err := st.UpdateStatusPage(ctx, pa, 2); err != nil {
		t.Fatalf("update a unchanged: %v", err)
	}

	pages, err := st.ListStatusPages(ctx)
	if err != nil || len(pages) != 3 || pages[0].Slug != "a" || pages[2].Slug != "c" {
		t.Fatalf("list: %+v, %v", pages, err)
	}
	n, err := st.CountStatusPages(ctx)
	if err != nil || n != 3 {
		t.Fatalf("count = %d, %v", n, err)
	}
	doms, err := st.ListStatusDomains(ctx)
	if err != nil || len(doms) != 1 || doms[0] != (StatusDomain{Domain: "a.example.test", Slug: "a", Published: false}) {
		t.Fatalf("domains: %+v, %v", doms, err)
	}
}

func TestStatusIncidents(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	pageID, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "A", Items: "[]", Theme: "auto"}, 1)
	if err != nil {
		t.Fatalf("create page: %v", err)
	}

	if _, err := st.CreateStatusIncident(ctx, &StatusIncident{PageID: 999, Title: "x", Status: "resolved", Body: ""}, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("incident on missing page: err = %v", err)
	}

	var ids []int64
	for i, title := range []string{"first", "second", "third"} {
		id, err := st.CreateStatusIncident(ctx, &StatusIncident{PageID: pageID, Title: title, Status: "investigating", Body: "b"}, int64(100+i))
		if err != nil {
			t.Fatalf("create incident: %v", err)
		}
		ids = append(ids, id)
	}

	list, err := st.ListStatusIncidents(ctx, pageID, 0, 2)
	if err != nil || len(list) != 2 || list[0].Title != "third" || list[1].Title != "second" {
		t.Fatalf("first page: %+v, %v", list, err)
	}
	list, err = st.ListStatusIncidents(ctx, pageID, list[1].ID, 2)
	if err != nil || len(list) != 1 || list[0].Title != "first" {
		t.Fatalf("second page: %+v, %v", list, err)
	}

	in, err := st.GetStatusIncident(ctx, ids[0])
	if err != nil || in.PageID != pageID || in.CreatedAt != 100 {
		t.Fatalf("get: %+v, %v", in, err)
	}
	in.Title, in.Status, in.Body = "first (edited)", "resolved", "done"
	if err := st.UpdateStatusIncident(ctx, in, 500); err != nil {
		t.Fatalf("update: %v", err)
	}
	in, _ = st.GetStatusIncident(ctx, ids[0])
	if in.Title != "first (edited)" || in.Status != "resolved" || in.Body != "done" || in.CreatedAt != 100 || in.UpdatedAt != 500 {
		t.Fatalf("after update: %+v", *in)
	}

	if err := st.DeleteStatusIncident(ctx, ids[1]); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := st.DeleteStatusIncident(ctx, ids[1]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}

	// Deleting the page removes its incidents.
	if err := st.DeleteStatusPage(ctx, pageID); err != nil {
		t.Fatalf("delete page: %v", err)
	}
	if _, err := st.GetStatusIncident(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("incident survived page delete: %v", err)
	}
}

// Slugs and domains are unique regardless of ASCII case, in the conflict
// check and in the schema itself (the validator is not the only guard).
func TestStatusPageSlugAndDomainIgnoreCase(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "foo", Title: "A", Domain: "status.example.test", Items: "[]", Theme: "auto"}, 1); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "Foo", Title: "B", Items: "[]", Theme: "auto"}, 1); !errors.Is(err, ErrStatusSlugTaken) {
		t.Fatalf("slug Foo after foo: err = %v, want ErrStatusSlugTaken", err)
	}
	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "bar", Title: "B", Domain: "Status.Example.TEST", Items: "[]", Theme: "auto"}, 1); !errors.Is(err, ErrStatusDomainTaken) {
		t.Fatalf("domain in other case: err = %v, want ErrStatusDomainTaken", err)
	}
	for _, q := range []string{
		`INSERT INTO status_pages(slug, title, created_at, updated_at) VALUES ('FOO', 'raw', 1, 1)`,
		`INSERT INTO status_pages(slug, title, domain, created_at, updated_at) VALUES ('raw', 'raw', 'STATUS.example.test', 1, 1)`,
	} {
		err := st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, q)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			t.Errorf("%s: err = %v, want a UNIQUE constraint failure", q, err)
		}
	}
	if n, err := st.CountStatusPages(ctx); err != nil || n != 1 {
		t.Fatalf("count = %d, %v; want 1", n, err)
	}
}
