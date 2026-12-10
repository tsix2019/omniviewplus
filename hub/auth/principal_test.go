package auth

import (
	"context"
	"testing"
)

func TestRoleAtLeast(t *testing.T) {
	cases := []struct {
		have, min Role
		want      bool
	}{
		{RoleViewer, RoleViewer, true},
		{RoleViewer, RoleOperator, false},
		{RoleViewer, RoleAdmin, false},
		{RoleOperator, RoleViewer, true},
		{RoleOperator, RoleOperator, true},
		{RoleOperator, RoleAdmin, false},
		{RoleAdmin, RoleViewer, true},
		{RoleAdmin, RoleOperator, true},
		{RoleAdmin, RoleAdmin, true},
		{Role("root"), RoleViewer, false},
		{Role(""), RoleViewer, false},
		{RoleAdmin, Role(""), false},
	}
	for _, c := range cases {
		if got := c.have.AtLeast(c.min); got != c.want {
			t.Errorf("%q.AtLeast(%q) = %v; want %v", c.have, c.min, got, c.want)
		}
	}
	if !RoleOperator.Valid() || Role("root").Valid() {
		t.Error("Valid() is wrong")
	}
}

func TestPrincipalContext(t *testing.T) {
	if p, ok := FromContext(context.Background()); ok || p != nil {
		t.Fatalf("empty context returned %+v, %v", p, ok)
	}
	want := &Principal{UserID: 3, Username: "ops", Role: RoleOperator, ViaToken: true, ReadOnly: true}
	got, ok := FromContext(WithPrincipal(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("FromContext = %+v, %v", got, ok)
	}
	if _, ok := FromContext(WithPrincipal(context.Background(), nil)); ok {
		t.Fatal("nil principal reported as present")
	}
}
