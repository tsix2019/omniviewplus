package alert

import (
	"reflect"
	"testing"
)

func TestPickMostSpecific(t *testing.T) {
	type rule struct {
		id         int
		typ, value string
	}
	scope := func(r rule) (string, string) { return r.typ, r.value }
	all := []rule{
		{1, "global", ""},
		{2, "global", ""},
		{3, "group", "edge"},
		{4, "group", "core"},
		{5, "device", "7"},
		{6, "device", "8"},
		{7, "device", "7"},
	}
	ids := func(rs []rule) []int {
		out := []int{}
		for _, r := range rs {
			out = append(out, r.id)
		}
		return out
	}
	cases := []struct {
		name     string
		rules    []rule
		deviceID int64
		group    string
		want     []int
	}{
		{"device level wins, all device rules kept", all, 7, "edge", []int{5, 7}},
		{"group level when no device rule", all, 9, "edge", []int{3}},
		{"global level when nothing more specific", all, 9, "lab", []int{1, 2}},
		{"empty group never matches a group rule", append([]rule{{8, "group", ""}}, all[:2]...), 9, "", []int{1, 2}},
		{"no rules", nil, 7, "edge", []int{}},
		{"only foreign device rules", all[5:6], 7, "edge", []int{}},
		{"no device (id 0) never matches a device rule", append([]rule{{9, "device", "0"}}, all[:2]...), 0, "", []int{1, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ids(pickMostSpecific(c.rules, scope, c.deviceID, c.group))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}
