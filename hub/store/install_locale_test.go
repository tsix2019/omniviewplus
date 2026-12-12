package store

import (
	"context"
	"testing"
)

func TestFirstAdminLocale(t *testing.T) {
	ctx := context.Background()
	st, _ := openTest(t)
	if loc, ok, err := st.FirstAdminLocale(ctx); err != nil || ok || loc != "" {
		t.Fatalf("no users: %q, %v, %v", loc, ok, err)
	}
	viewer, err := st.CreateUser(ctx, "v", "h", "viewer", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.CreateUser(ctx, "a1", "h", "admin", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.CreateUser(ctx, "a2", "h", "admin", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	for id, loc := range map[int64]string{viewer: "en", first: "zh-CN", second: "en"} {
		if err := st.SetUserLocale(ctx, id, loc); err != nil {
			t.Fatal(err)
		}
	}
	if loc, ok, err := st.FirstAdminLocale(ctx); err != nil || !ok || loc != "zh-CN" {
		t.Fatalf("first admin: %q, %v, %v", loc, ok, err)
	}
}
