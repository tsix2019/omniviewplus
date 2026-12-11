package store

import (
	"context"
	"errors"
	"testing"
)

func TestSilenceCRUD(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()

	id1, err := st.CreateSilence(ctx, &Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200, Reason: "maintenance", CreatedBy: "alice", CreatedAt: 90})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id2, err := st.CreateSilence(ctx, &Silence{ScopeType: "device", ScopeValue: "12", StartsAt: 300, EndsAt: 400, CreatedBy: "bob", CreatedAt: 290})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	list, err := st.ListSilences(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].ID != id2 || list[1].ID != id1 {
		t.Fatalf("unexpected order: %+v", list)
	}
	want := Silence{ID: id1, ScopeType: "global", StartsAt: 100, EndsAt: 200, Reason: "maintenance", CreatedBy: "alice", CreatedAt: 90, TZ: "UTC"}
	if list[1] != want {
		t.Fatalf("got %+v, want %+v", list[1], want)
	}
	if list[0].ScopeValue != "12" || list[0].Reason != "" {
		t.Fatalf("unexpected second: %+v", list[0])
	}

	if err := st.DeleteSilence(ctx, id1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := st.DeleteSilence(ctx, id1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: got %v", err)
	}
	list, _ = st.ListSilences(ctx)
	if len(list) != 1 || list[0].ID != id2 {
		t.Fatalf("unexpected list after delete: %+v", list)
	}
}

func TestListSilencesEmptyIsNonNil(t *testing.T) {
	st := p5Store(t)
	list, err := st.ListSilences(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("want non-nil empty slice, got %#v", list)
	}
}
