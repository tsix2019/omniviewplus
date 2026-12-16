package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestChannelCRUD(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()

	id, err := st.CreateChannel(ctx, &Channel{Name: "ops", Type: "feishu", ConfigEnc: []byte{1, 2, 3}, Enabled: true, MinSeverity: "warning", CreatedAt: 1000})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.CreateChannel(ctx, &Channel{Name: "ops", Type: "wecom", ConfigEnc: []byte{9}, Enabled: true, MinSeverity: "info", CreatedAt: 1001}); !errors.Is(err, ErrChannelNameTaken) {
		t.Fatalf("duplicate name: got %v, want ErrChannelNameTaken", err)
	}
	id2, err := st.CreateChannel(ctx, &Channel{Name: "pager", Type: "bark", ConfigEnc: []byte{4}, Enabled: false, MinSeverity: "critical", CreatedAt: 1002})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	got, err := st.GetChannel(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "ops" || got.Type != "feishu" || !bytes.Equal(got.ConfigEnc, []byte{1, 2, 3}) || !got.Enabled || got.MinSeverity != "warning" || got.CreatedAt != 1000 {
		t.Fatalf("unexpected channel: %+v", got)
	}

	got.Name, got.Enabled, got.MinSeverity, got.ConfigEnc = "ops2", false, "info", []byte{7}
	if err := st.UpdateChannel(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := st.UpdateChannel(ctx, &Channel{ID: id, Name: "pager", ConfigEnc: []byte{7}, MinSeverity: "info"}); !errors.Is(err, ErrChannelNameTaken) {
		t.Fatalf("rename to taken name: got %v", err)
	}
	if err := st.UpdateChannel(ctx, &Channel{ID: 999, Name: "x", ConfigEnc: []byte{7}, MinSeverity: "info"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: got %v", err)
	}

	list, err := st.ListChannels(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].ID != id || list[0].Name != "ops2" || list[0].Enabled || list[1].ID != id2 {
		t.Fatalf("unexpected list: %+v", list)
	}

	if err := st.DeleteChannel(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetChannel(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: got %v", err)
	}
	if err := st.DeleteChannel(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: got %v", err)
	}
}

func TestDeleteChannelStripsRuleReferences(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	a, _ := st.CreateChannel(ctx, &Channel{Name: "a", Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	b, _ := st.CreateChannel(ctx, &Channel{Name: "b", Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if a != 1 || b != 2 {
		t.Fatalf("unexpected ids %d %d", a, b)
	}
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO alert_rules(name,scope_type,kind,channel_ids,created_at) VALUES
			('r1','global','offline','[1,2]',1), ('r2','global','probe','[1]',1), ('r3','global','metric','[2]',1)`)
		return err
	})
	if err != nil {
		t.Fatalf("seed rules: %v", err)
	}
	if err := st.DeleteChannel(ctx, a); err != nil {
		t.Fatalf("delete: %v", err)
	}
	want := map[string]string{"r1": "[2]", "r2": "[]", "r3": "[2]"}
	rows, err := st.Reader().QueryContext(ctx, `SELECT name, channel_ids FROM alert_rules`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, ids string
		if err := rows.Scan(&name, &ids); err != nil {
			t.Fatal(err)
		}
		if ids != want[name] {
			t.Errorf("rule %s: channel_ids = %s, want %s", name, ids, want[name])
		}
	}
}

func TestInsertSystemAudit(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	if err := st.InsertSystemAudit(ctx, 5000, "notify.failed", "channels", map[string]any{"title": "x"}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	var at int64
	var userID sql.NullInt64
	var username, ip, action, target, detail string
	err := st.Reader().QueryRowContext(ctx, `SELECT at,user_id,username,ip,action,target,detail FROM audit_log`).
		Scan(&at, &userID, &username, &ip, &action, &target, &detail)
	if err != nil {
		t.Fatal(err)
	}
	if at != 5000 || userID.Valid || username != "system" || ip != "" || action != "notify.failed" || target != "channels" || detail != `{"title":"x"}` {
		t.Fatalf("unexpected row: %d %v %q %q %q %q %q", at, userID, username, ip, action, target, detail)
	}
}

func TestListChannelsEmptyNonNil(t *testing.T) {
	st := p5Store(t)
	list, err := st.ListChannels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("want non-nil empty slice, got %#v", list)
	}
}

func seedRules(t *testing.T, st *Store, values string) {
	t.Helper()
	ctx := context.Background()
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO alert_rules(name,scope_type,kind,channel_ids,created_at) VALUES `+values)
		return err
	})
	if err != nil {
		t.Fatalf("seed rules: %v", err)
	}
}

func ruleChannelIDs(t *testing.T, st *Store, name string) string {
	t.Helper()
	var ids string
	if err := st.Reader().QueryRowContext(context.Background(), `SELECT channel_ids FROM alert_rules WHERE name=?`, name).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestDeleteChannelMalformedRuleLeftUnchanged(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	id, _ := st.CreateChannel(ctx, &Channel{Name: "a", Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	seedRules(t, st, `('bad','global','offline','not json',1), ('ok','global','probe','[1]',1)`)
	if err := st.DeleteChannel(ctx, id); err != nil {
		t.Fatalf("delete must succeed despite malformed rule: %v", err)
	}
	if got := ruleChannelIDs(t, st, "bad"); got != "not json" {
		t.Errorf("malformed rule changed: %q", got)
	}
	if got := ruleChannelIDs(t, st, "ok"); got != "[]" {
		t.Errorf("ok rule = %q, want []", got)
	}
}

func TestDeleteChannelDoesNotMatchIDSubstrings(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	var first int64
	for i := 1; i <= 12; i++ {
		id, err := st.CreateChannel(ctx, &Channel{Name: string(rune('a' + i)), Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			first = id
		}
	}
	seedRules(t, st, `('r','global','offline','[1,12]',1)`)
	if err := st.DeleteChannel(ctx, first); err != nil {
		t.Fatal(err)
	}
	if got := ruleChannelIDs(t, st, "r"); got != "[12]" {
		t.Errorf("channel_ids = %q, want [12]", got)
	}
}

func TestUpdateChannelKeepsTypeAndCreatedAt(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	id, _ := st.CreateChannel(ctx, &Channel{Name: "a", Type: "feishu", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1000})
	err := st.UpdateChannel(ctx, &Channel{ID: id, Name: "b", Type: "bark", ConfigEnc: []byte{2}, Enabled: false, MinSeverity: "critical", CreatedAt: 9999})
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.GetChannel(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "feishu" || got.CreatedAt != 1000 || got.Name != "b" || got.Enabled || got.MinSeverity != "critical" || !bytes.Equal(got.ConfigEnc, []byte{2}) {
		t.Fatalf("unexpected row: %+v", got)
	}
}

func TestUpdateChannelFailedRenameLeavesRowUnchanged(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	id, _ := st.CreateChannel(ctx, &Channel{Name: "a", Type: "feishu", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1000})
	_, _ = st.CreateChannel(ctx, &Channel{Name: "taken", Type: "bark", ConfigEnc: []byte{3}, Enabled: true, MinSeverity: "info", CreatedAt: 1001})
	err := st.UpdateChannel(ctx, &Channel{ID: id, Name: "taken", ConfigEnc: []byte{9}, Enabled: false, MinSeverity: "critical"})
	if !errors.Is(err, ErrChannelNameTaken) {
		t.Fatalf("got %v", err)
	}
	got, err := st.GetChannel(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "a" || !bytes.Equal(got.ConfigEnc, []byte{1}) || !got.Enabled || got.MinSeverity != "info" || got.Type != "feishu" || got.CreatedAt != 1000 {
		t.Fatalf("row changed: %+v", got)
	}
}

// A deleted channel is also removed from every escalation list, so that no
// escalation is addressed to a channel that no longer exists.
func TestDeleteChannelStripsEscalationReferences(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	a, _ := st.CreateChannel(ctx, &Channel{Name: "a", Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	b, _ := st.CreateChannel(ctx, &Channel{Name: "b", Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO alert_rules(name,scope_type,kind,channel_ids,escalate_channel_ids,created_at) VALUES
			('r1','global','offline','[1]','[1,2]',1), ('r2','global','probe','[]','[1]',1), ('r3','global','metric','[2]','not json',1)`)
		return err
	})
	if err != nil {
		t.Fatalf("seed rules: %v", err)
	}
	if a != 1 || b != 2 {
		t.Fatalf("unexpected ids %d %d", a, b)
	}
	if err := st.DeleteChannel(ctx, a); err != nil {
		t.Fatalf("delete: %v", err)
	}
	want := map[string][2]string{"r1": {"[]", "[2]"}, "r2": {"[]", "[]"}, "r3": {"[2]", "not json"}}
	rows, err := st.Reader().QueryContext(ctx, `SELECT name, channel_ids, escalate_channel_ids FROM alert_rules`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, ids, esc string
		if err := rows.Scan(&name, &ids, &esc); err != nil {
			t.Fatal(err)
		}
		if got := [2]string{ids, esc}; got != want[name] {
			t.Errorf("rule %s: (channel_ids, escalate_channel_ids) = %v, want %v", name, got, want[name])
		}
	}
}

// A deleted channel is also removed from every report's channel list (B2), so
// a new channel that takes the freed id does not start receiving the report.
// Unlike a rule, a report whose list becomes empty is disabled (P5-l) rather
// than widened to every enabled channel; a malformed list is left unchanged.
func TestDeleteChannelStripsReportReferences(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	a, _ := st.CreateChannel(ctx, &Channel{Name: "a", Type: "email", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	b, _ := st.CreateChannel(ctx, &Channel{Name: "b", Type: "email", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if a != 1 || b != 2 {
		t.Fatalf("unexpected ids %d %d", a, b)
	}
	mustExec(t, st, `INSERT INTO reports(name, period, scope_type, channel_ids, created_at) VALUES
		('both', 'weekly', 'global', '[1,2]', 1), ('only', 'weekly', 'global', '[2]', 1),
		('other', 'monthly', 'global', '[1]', 1), ('bad', 'weekly', 'global', 'not json', 1)`)
	seedRules(t, st, `('r','global','offline','[1,2]',1), ('r-only','global','offline','[2]',1)`)
	// b is the newest channel, so SQLite hands its id to the next one.
	if err := st.DeleteChannel(ctx, b); err != nil {
		t.Fatalf("delete: %v", err)
	}
	type state struct {
		ids     string
		enabled int64
	}
	for name, want := range map[string]state{
		"both": {"[1]", 1}, "only": {"[]", 0}, "other": {"[1]", 1}, "bad": {"not json", 1},
	} {
		var got state
		if err := st.Reader().QueryRowContext(ctx, `SELECT channel_ids, enabled FROM reports WHERE name = ?`, name).
			Scan(&got.ids, &got.enabled); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("report %s: (channel_ids, enabled) = %v, want %v", name, got, want)
		}
	}
	// Rules keep failing open: an emptied list means every enabled channel.
	for name, want := range map[string]string{"r": "[1]", "r-only": "[]"} {
		if got := ruleChannelIDs(t, st, name); got != want {
			t.Errorf("rule %s: channel_ids = %s, want %s", name, got, want)
		}
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM alert_rules WHERE enabled = 0`); n != 0 {
		t.Errorf("%d rules were disabled by the channel delete", n)
	}

	// The next channel reuses id 2 and is not on any report.
	c, _ := st.CreateChannel(ctx, &Channel{Name: "c", Type: "email", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 2})
	if c != b {
		t.Fatalf("new channel id = %d, want the reused id %d", c, b)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM reports WHERE channel_ids LIKE '%2%'`); n != 0 {
		t.Errorf("%d reports address the new channel", n)
	}
}

// A report that keeps at least one channel after a channel delete stays
// enabled; only one whose list loses its last id is disabled (P5-l). A report
// that never named the channel is not touched, even when its list is empty.
func TestDeleteChannelKeepsReportsWithChannelsLeftEnabled(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	for _, name := range []string{"a", "b", "c"} {
		if _, err := st.CreateChannel(ctx, &Channel{Name: name, Type: "email", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(t, st, `INSERT INTO reports(name, period, scope_type, channel_ids, enabled, created_at) VALUES
		('two left', 'weekly', 'global', '[1,2,3]', 1, 1), ('all channels', 'weekly', 'global', '[]', 1, 1),
		('last one', 'weekly', 'global', '[2]', 1, 1)`)
	if err := st.DeleteChannel(ctx, 2); err != nil {
		t.Fatal(err)
	}
	reports, err := st.ListReports(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range reports {
		got[r.Name] = fmt.Sprintf("%v %v", r.ChannelIDs, r.Enabled)
	}
	want := map[string]string{"two left": "[1 3] true", "all channels": "[] true", "last one": "[] false"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reports after the delete = %v\nwant %v", got, want)
	}
}
