package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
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
