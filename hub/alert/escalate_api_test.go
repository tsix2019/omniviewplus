package alert

import (
	"reflect"
	"testing"
)

func TestNormalizeEscalation(t *testing.T) {
	many := make([]int64, 21)
	for i := range many {
		many[i] = int64(i + 1)
	}
	cases := []struct {
		name    string
		after   int64
		ids     []int64
		wantErr bool
		wantIDs []int64
	}{
		{"defaults", 0, nil, false, []int64{}},
		{"typical", 900, []int64{3, 4}, false, []int64{3, 4}},
		{"duplicates removed, order kept", 60, []int64{4, 3, 4}, false, []int64{4, 3}},
		{"upper bound", 604800, []int64{1}, false, []int64{1}},
		{"negative delay", -1, nil, true, nil},
		{"delay above one week", 604801, nil, true, nil},
		{"zero id", 60, []int64{0}, true, nil},
		{"negative id", 60, []int64{-2}, true, nil},
		{"too many ids", 60, many, true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := normalizeEscalation(c.after, c.ids)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if err != nil {
				return
			}
			if got.AfterSec != c.after || !reflect.DeepEqual(got.ChannelIDs, c.wantIDs) {
				t.Fatalf("got %+v, want after=%d ids=%v", got, c.after, c.wantIDs)
			}
		})
	}
}
