package store

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

// A channel delete that leaves a report with app channels only disables it,
// as one that leaves it with none does (P5-l): the phone app never receives
// reports (P5-f), so the report would reach nobody. Only reports whose list
// the delete changed are judged; rules keep failing open.
func TestDeleteChannelDisablesReportsLeftWithAppChannelsOnly(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	for _, c := range []struct{ name, typ string }{{"mail", "email"}, {"phones", AppChannelType}, {"mail2", "email"}} {
		if _, err := st.CreateChannel(ctx, &Channel{Name: c.name, Type: c.typ, ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	// Channel ids: mail 1, phones 2, mail2 3.
	mustExec(t, st, `INSERT INTO reports(name, period, scope_type, channel_ids, enabled, created_at) VALUES
		('mail+app', 'weekly', 'global', '[1,2]', 1, 1), ('two mails', 'weekly', 'global', '[1,3]', 1, 1),
		('app+mail2', 'weekly', 'global', '[2,3]', 1, 1), ('app only', 'weekly', 'global', '[2]', 1, 1)`)
	seedRules(t, st, `('r','global','offline','[1,2]',1)`)
	state := func() map[string]string {
		t.Helper()
		reports, err := st.ListReports(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, r := range reports {
			got[r.Name] = fmt.Sprintf("%v %v", r.ChannelIDs, r.Enabled)
		}
		return got
	}

	if err := st.DeleteChannel(ctx, 1); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"mail+app": "[2] false", "two mails": "[3] true", "app+mail2": "[2 3] true", "app only": "[2] true"}
	if got := state(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after deleting mail: %v\nwant %v", got, want)
	}
	if got := ruleChannelIDs(t, st, "r"); got != "[2]" {
		t.Errorf("rule channel_ids = %s, want [2]", got)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM alert_rules WHERE enabled = 0`); n != 0 {
		t.Errorf("%d rules were disabled by the channel delete", n)
	}

	if err := st.DeleteChannel(ctx, 3); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"mail+app": "[2] false", "two mails": "[] false", "app+mail2": "[2] false", "app only": "[2] true"}
	if got := state(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after deleting mail2: %v\nwant %v", got, want)
	}
}
