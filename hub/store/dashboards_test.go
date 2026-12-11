package store

import (
	"context"
	"errors"
	"sync"
	"testing"
)

const emptyLayout = `{"cols":12,"widgets":[]}`

func seedDashboardUsers(t *testing.T, st *Store) {
	t.Helper()
	displayExec(t, st, `INSERT INTO users(id, username, password_hash, role, created_at)
		VALUES (1, 'alice', 'x', 'viewer', 1), (2, 'bob', 'x', 'viewer', 1)`)
}

func TestDashboardCreateGetUpdateDelete(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDashboardUsers(t, st)

	id, err := st.CreateDashboard(ctx, &Dashboard{Name: "Main", OwnerID: 1, Layout: emptyLayout}, 1000)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetDashboard(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "Main" || got.OwnerID != 1 || got.OwnerName != "alice" || got.Shared ||
		got.Layout != emptyLayout || got.CreatedAt != 1000 || got.UpdatedAt != 1000 {
		t.Fatalf("unexpected dashboard: %+v", got)
	}

	if err := st.UpdateDashboard(ctx, id, "Renamed", true, `{"cols":6,"widgets":[]}`, 2000); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ = st.GetDashboard(ctx, id)
	if got.Name != "Renamed" || !got.Shared || got.Layout != `{"cols":6,"widgets":[]}` ||
		got.CreatedAt != 1000 || got.UpdatedAt != 2000 {
		t.Fatalf("unexpected dashboard after update: %+v", got)
	}

	if err := st.DeleteDashboard(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetDashboard(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete: err = %v, want ErrNotFound", err)
	}
	if err := st.UpdateDashboard(ctx, id, "x", false, emptyLayout, 3000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: err = %v, want ErrNotFound", err)
	}
	if err := st.DeleteDashboard(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: err = %v, want ErrNotFound", err)
	}
}

func TestDashboardListVisibility(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDashboardUsers(t, st)

	mustCreate := func(name string, owner int64, shared bool) {
		t.Helper()
		if _, err := st.CreateDashboard(ctx, &Dashboard{Name: name, OwnerID: owner, Shared: shared, Layout: emptyLayout}, 1); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	mustCreate("alice-private", 1, false)
	mustCreate("alice-shared", 1, true)
	mustCreate("bob-private", 2, false)

	names := func(ds []Dashboard) []string {
		out := make([]string, len(ds))
		for i, d := range ds {
			out[i] = d.Name
		}
		return out
	}
	cases := []struct {
		name   string
		userID int64
		all    bool
		want   []string
	}{
		{"owner sees own and shared", 1, false, []string{"alice-private", "alice-shared"}},
		{"other user sees own and shared", 2, false, []string{"alice-shared", "bob-private"}},
		{"all returns everything", 2, true, []string{"alice-private", "alice-shared", "bob-private"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := st.ListDashboards(ctx, tc.userID, tc.all)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			g := names(got)
			if len(g) != len(tc.want) {
				t.Fatalf("got %v, want %v", g, tc.want)
			}
			for i := range g {
				if g[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", g, tc.want)
				}
			}
		})
	}

	n, err := st.CountDashboardsByOwner(ctx, 1)
	if err != nil || n != 2 {
		t.Fatalf("count = %d, %v; want 2", n, err)
	}
}

func TestDashboardDeletedWithOwner(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDashboardUsers(t, st)
	id, err := st.CreateDashboard(ctx, &Dashboard{Name: "Main", OwnerID: 1, Layout: emptyLayout}, 1)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	displayExec(t, st, `DELETE FROM users WHERE id = 1`)
	if _, err := st.GetDashboard(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// TestCreateDashboardWithinLimit checks that the per-owner limit holds under
// concurrent creates: the count and the insert share one write transaction.
func TestCreateDashboardWithinLimit(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDashboardUsers(t, st)

	const limit, tries = 5, 20
	var wg sync.WaitGroup
	errs := make(chan error, tries)
	for range tries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.CreateDashboardWithin(ctx, &Dashboard{Name: "d", OwnerID: 1, Layout: emptyLayout}, limit, 1)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	created, refused := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, ErrDashboardLimit):
			refused++
		default:
			t.Fatalf("create: %v", err)
		}
	}
	n, err := st.CountDashboardsByOwner(ctx, 1)
	if err != nil || n != limit || created != limit || refused != tries-limit {
		t.Fatalf("count %d (%v), created %d, refused %d; want %d, %d, %d", n, err, created, refused, limit, limit, tries-limit)
	}
	// The limit is per owner.
	if _, err := st.CreateDashboardWithin(ctx, &Dashboard{Name: "d", OwnerID: 2, Layout: emptyLayout}, limit, 1); err != nil {
		t.Fatalf("other owner: %v", err)
	}
}
