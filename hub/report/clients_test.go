package report

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// Per-client router traffic never reaches a report: Build reads history
// through the store's generic readers, which deny client.* series. With
// client series and a clients snapshot added, the hand-worked example's
// document is unchanged.
func TestBuildIgnoresClientData(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	const mac = "a4:83:e7:12:34:56"
	for _, metric := range []string{"client.rx_bps", "client.tx_total"} {
		id := fxExec(t, st, `INSERT INTO series (device_id, metric, label, last_ts) VALUES (?, ?, ?, ?)`, f.web, metric, mac, f.end)
		for k := int64(1); k <= 48; k++ {
			fxExec(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, 99, 99, 60)`, id, f.start+k*hourMS)
		}
	}
	if err := st.SaveInventory(context.Background(), f.web, "clients", []byte(`{"clients":[{"mac":"`+mac+`","hostname":"alice-iphone"}],"total":1}`)); err != nil {
		t.Fatal(err)
	}
	r := &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "global"}
	got, err := Build(context.Background(), st, r, weeklyUTC().PeriodBefore(f.now), f.now)
	if err != nil {
		t.Fatal(err)
	}
	if want := wantGlobal(f); !reflect.DeepEqual(got, want) {
		t.Fatalf("doc =\n%s\nwant\n%s", showDoc(got), showDoc(want))
	}
	if s := showDoc(got); strings.Contains(s, mac) || strings.Contains(s, "client.") || strings.Contains(s, "alice-iphone") {
		t.Fatalf("report leaked client data:\n%s", s)
	}
}
