package journal

import "testing"

func TestCanRead(t *testing.T) {
	groups := map[string]int{"systemd-journal": 101, "adm": 4}
	lookup := func(name string) (int, bool) { id, ok := groups[name]; return id, ok }
	cases := []struct {
		name string
		euid int
		gids []int
		want bool
	}{
		{"root", 0, nil, true},
		{"member of systemd-journal", 998, []int{998, 101}, true},
		{"member of adm", 998, []int{4}, true},
		{"unrelated groups", 998, []int{998, 27}, false},
		{"no groups", 998, nil, false},
	}
	for _, c := range cases {
		if got := canRead(c.euid, c.gids, lookup); got != c.want {
			t.Errorf("%s: canRead = %v, want %v", c.name, got, c.want)
		}
	}
	// wheel does not exist in this lookup; a gid that happens to be 0 must not match it.
	if canRead(998, []int{0}, lookup) {
		t.Error("a missing group must never match")
	}
}
