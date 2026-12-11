package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

// TestCreateStatusPageWithinCap: the page count and the insert share one
// write transaction, so concurrent creates never overshoot the cap.
func TestCreateStatusPageWithinCap(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	const max = 10
	for i := 0; i < max-3; i++ {
		if _, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: fmt.Sprintf("p%d", i), Title: "P", Items: "[]", Theme: "auto"}, max, 1000); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	const workers = 20
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = st.CreateStatusPageWithin(ctx, &StatusPage{Slug: fmt.Sprintf("c%d", i), Title: "C", Items: "[]", Theme: "auto"}, max, 1000)
		}()
	}
	wg.Wait()
	var ok, limited int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrStatusPageLimit):
			limited++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	n, err := st.CountStatusPages(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if ok != 3 || limited != workers-3 || n != max {
		t.Fatalf("created %d, limited %d, pages %d; want 3, %d, %d", ok, limited, n, workers-3, max)
	}
	// maxPages <= 0 means no cap.
	if _, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "uncapped", Title: "U", Items: "[]", Theme: "auto"}, 0, 1000); err != nil {
		t.Fatalf("uncapped create: %v", err)
	}
}

// TestStatusPageWithinChecksItems: every device and probe an item names
// must exist when the row is written. A delete that commits after the
// route validated the input (and pruned the pages, D19) cannot leave a
// page pointing at a free id that a new device would then take.
func TestStatusPageWithinChecksItems(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (2, 'd2', 'h2', 1), (3, 'd3', 'h3', 1)`)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES (4, 3, 'p4', 'http', 'https://a.test', 1)`)
	displayExec(t, st, `INSERT INTO probes(id, device_id, runner, name, kind, target, created_at) VALUES (5, NULL, 'hub', 'p5', 'http', 'https://b.test', 1)`)

	items := `[{"type":"heading","id":0,"name":"H"},{"type":"device","id":2,"name":"D"},{"type":"probe","id":4,"name":"P"},{"type":"probe","id":5,"name":"Hub"}]`
	id, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "main", Title: "Main", Items: items, Theme: "auto"}, 50, 1000)
	if err != nil {
		t.Fatalf("create with existing items: %v", err)
	}

	// The device and the probe go away between validation and the write.
	if err := st.DeleteDevice(ctx, 2); err != nil {
		t.Fatalf("DeleteDevice: %v", err)
	}
	if err := st.DeleteProbe(ctx, 4); err != nil {
		t.Fatalf("DeleteProbe: %v", err)
	}

	missing := func(err error, typ string, itemID int64, index int) {
		t.Helper()
		var me *StatusItemMissingError
		if !errors.Is(err, ErrStatusItemMissing) || !errors.As(err, &me) || me.Type != typ || me.ID != itemID || me.Index != index {
			t.Fatalf("err = %v (%+v), want missing %s %d at items[%d]", err, me, typ, itemID, index)
		}
	}
	_, err = st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "other", Title: "O", Items: items, Theme: "auto"}, 50, 2000)
	missing(err, "device", 2, 1)
	upd := &StatusPage{ID: id, Slug: "main", Title: "Main", Items: items, Theme: "auto"}
	missing(st.UpdateStatusPageChecked(ctx, upd, 2000), "device", 2, 1)
	upd.Items = `[{"type":"probe","id":5,"name":"Hub"},{"type":"probe","id":4,"name":"P"}]`
	missing(st.UpdateStatusPageChecked(ctx, upd, 2000), "probe", 4, 1)
	// Types are told apart: device 4 does not exist, probe 4 did.
	upd.Items = `[{"type":"device","id":3,"name":"D3"},{"type":"device","id":5,"name":"X"}]`
	missing(st.UpdateStatusPageChecked(ctx, upd, 2000), "device", 5, 1)

	// Nothing was written by the refused calls.
	if n, _ := st.CountStatusPages(ctx); n != 1 {
		t.Fatalf("pages = %d, want 1", n)
	}
	got, err := st.GetStatusPage(ctx, id)
	if err != nil || got.UpdatedAt == 2000 {
		t.Fatalf("page after refused updates: %+v, %v", got, err)
	}

	upd.Items = `[{"type":"device","id":3,"name":"D3"},{"type":"probe","id":5,"name":"Hub"}]`
	if err := st.UpdateStatusPageChecked(ctx, upd, 3000); err != nil {
		t.Fatalf("update with existing items: %v", err)
	}
	if err := st.UpdateStatusPageChecked(ctx, &StatusPage{ID: 999, Slug: "x", Title: "X", Items: "[]", Theme: "auto"}, 3000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing page: %v", err)
	}
	if _, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "bad", Title: "B", Items: "{", Theme: "auto"}, 50, 3000); err == nil {
		t.Fatalf("malformed items accepted")
	}
}

// TestStatusPageWithinErrorOrder: an unknown item is reported before a
// slug conflict or the cap, as the route validated items first.
func TestStatusPageWithinErrorOrder(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	if _, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "main", Title: "M", Items: "[]", Theme: "auto"}, 1, 1000); err != nil {
		t.Fatalf("create: %v", err)
	}
	ghost := `[{"type":"device","id":9,"name":"Ghost"}]`
	if _, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "main", Title: "M", Items: ghost, Theme: "auto"}, 1, 1000); !errors.Is(err, ErrStatusItemMissing) {
		t.Fatalf("ghost item with a taken slug at the cap: %v", err)
	}
	if _, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "main", Title: "M", Items: "[]", Theme: "auto"}, 1, 1000); !errors.Is(err, ErrStatusSlugTaken) {
		t.Fatalf("taken slug at the cap: %v", err)
	}
	if _, err := st.CreateStatusPageWithin(ctx, &StatusPage{Slug: "next", Title: "N", Items: "[]", Theme: "auto"}, 1, 1000); !errors.Is(err, ErrStatusPageLimit) {
		t.Fatalf("at the cap: %v", err)
	}
}
