package alert

import (
	"context"
	"fmt"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

type channelDigestBody struct {
	ID        int64 `json:"id"`
	DigestSec int   `json:"digest_sec"`
}

func TestChannelDigestSetting(t *testing.T) {
	e := newAPIEnv(t)
	hook := newHookServer(t)
	op := auth.RoleOperator
	cfg := map[string]any{"url": hook.URL + "/hook"}
	ctx := context.Background()

	plain := into[channelDigestBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "plain", "type": "webhook", "config": cfg}), 201)
	if plain.DigestSec != 0 {
		t.Fatalf("default digest_sec = %d, want 0", plain.DigestSec)
	}
	c := into[channelDigestBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "merged", "type": "webhook", "config": cfg, "digest_sec": 300}), 201)
	if c.DigestSec != 300 {
		t.Fatalf("created digest_sec = %d, want 300", c.DigestSec)
	}
	if stored, err := e.st.GetChannel(ctx, c.ID); err != nil || stored.DigestSec != 300 {
		t.Fatalf("stored: %+v, %v", stored, err)
	}
	if d := e.lastAuditDetail("channel.create"); d["digest_sec"] != float64(300) {
		t.Fatalf("channel.create detail: %+v", d)
	}

	path := fmt.Sprintf("/api/v1/channels/%d", c.ID)
	// An update that leaves the field out keeps the stored period, so a
	// client that does not know it cannot turn a digest off by accident.
	if got := into[channelDigestBody](t, e.call(op, "PUT", path, map[string]any{"name": "merged", "config": cfg}), 200); got.DigestSec != 300 {
		t.Fatalf("omitted on update: digest_sec = %d, want 300", got.DigestSec)
	}
	for _, sec := range []int{0, 60, 900, 1800} {
		got := into[channelDigestBody](t, e.call(op, "PUT", path, map[string]any{"name": "merged", "config": cfg, "digest_sec": sec}), 200)
		if got.DigestSec != sec {
			t.Fatalf("PUT digest_sec %d: got %d", sec, got.DigestSec)
		}
	}
	if d := e.lastAuditDetail("channel.update"); d["digest_sec"] != float64(1800) {
		t.Fatalf("channel.update detail: %+v", d)
	}
	list := into[listJSON[channelDigestBody]](t, e.call(op, "GET", "/api/v1/channels", nil), 200)
	if len(list.Items) != 2 || list.Items[1].DigestSec != 1800 {
		t.Fatalf("list: %+v", list.Items)
	}

	// Any other value is a 400 and changes nothing.
	for _, sec := range []int{-1, 1, 59, 120, 301, 3600} {
		if rec := e.call(op, "POST", "/api/v1/channels", map[string]any{"name": fmt.Sprintf("bad %d", sec), "type": "webhook", "config": cfg, "digest_sec": sec}); rec.Status != 400 || rec.ErrorCode() != "bad_request" {
			t.Errorf("POST digest_sec %d: status %d %s", sec, rec.Status, rec.Body)
		}
		if rec := e.call(op, "PUT", path, map[string]any{"name": "merged", "config": cfg, "digest_sec": sec}); rec.Status != 400 || rec.ErrorCode() != "bad_request" {
			t.Errorf("PUT digest_sec %d: status %d %s", sec, rec.Status, rec.Body)
		}
	}
	if stored, err := e.st.GetChannel(ctx, c.ID); err != nil || stored.DigestSec != 1800 {
		t.Fatalf("after rejected updates: %+v, %v", stored, err)
	}

	// Setting the period takes the same role as editing the channel.
	e.checkRoles([]roleCase{
		{"PUT", path, map[string]any{"name": "merged", "config": cfg, "digest_sec": 60}, auth.RoleOperator},
	})
}
