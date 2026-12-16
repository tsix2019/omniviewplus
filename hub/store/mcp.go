package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Read-only queries for the MCP tools. They select only the columns the tools
// return; nothing here writes.

type MCPAlert struct {
	ID         int64
	DeviceID   int64 // 0 for alerts of hub-run probes
	DeviceName string
	Kind       string
	Severity   string
	Title      string
	Detail     string
	Value      *float64
	FiredAt    int64
	ResolvedAt *int64
	AckedAt    *int64
}

type MCPAlertFilter struct {
	State    string // "firing", "resolved" or "all"
	DeviceID int64  // 0: every device
	Limit    int    // 1..200, default 50
}

func (s *Store) MCPAlerts(ctx context.Context, f MCPAlertFilter) ([]MCPAlert, error) {
	var where []string
	var args []any
	switch f.State {
	case "firing":
		where = append(where, "a.resolved_at IS NULL")
	case "resolved":
		where = append(where, "a.resolved_at IS NOT NULL")
	case "all":
	default:
		return nil, fmt.Errorf("store: unknown alert state %q", f.State)
	}
	if f.DeviceID != 0 {
		where = append(where, "a.device_id = ?")
		args = append(args, f.DeviceID)
	}
	limit := f.Limit
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	q := `SELECT a.id, COALESCE(a.device_id, 0), COALESCE(d.name, ''), a.kind, a.severity, a.title, a.detail,
	             a.value, a.fired_at, a.resolved_at, a.acked_at
	      FROM alerts a LEFT JOIN devices d ON d.id = a.device_id`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY a.fired_at DESC, a.id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPAlert{}
	for rows.Next() {
		var a MCPAlert
		var value sql.NullFloat64
		var resolved, acked sql.NullInt64
		if err := rows.Scan(&a.ID, &a.DeviceID, &a.DeviceName, &a.Kind, &a.Severity, &a.Title, &a.Detail,
			&value, &a.FiredAt, &resolved, &acked); err != nil {
			return nil, err
		}
		if value.Valid {
			v := value.Float64
			a.Value = &v
		}
		if resolved.Valid {
			v := resolved.Int64
			a.ResolvedAt = &v
		}
		if acked.Valid {
			v := acked.Int64
			a.AckedAt = &v
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

type MCPProbe struct {
	ID            int64
	DeviceID      int64 // 0 for probes run by the hub
	DeviceName    string
	Name          string
	Kind          string
	Target        string
	Enabled       bool
	LastOK        *bool // nil: never checked
	LastCheckedAt int64
}

func (s *Store) MCPProbes(ctx context.Context, deviceID int64, failingOnly bool) ([]MCPProbe, error) {
	var where []string
	var args []any
	if deviceID != 0 {
		where = append(where, "p.device_id = ?")
		args = append(args, deviceID)
	}
	if failingOnly {
		where = append(where, "p.enabled = 1 AND p.last_ok = 0")
	}
	q := `SELECT p.id, COALESCE(p.device_id, 0), COALESCE(d.name, ''), p.name, p.kind, p.target,
	             p.enabled, p.last_ok, p.last_checked_at
	      FROM probes p LEFT JOIN devices d ON d.id = p.device_id`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY COALESCE(p.device_id, 0), p.name, p.id"

	rows, err := s.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPProbe{}
	for rows.Next() {
		var p MCPProbe
		var enabled int64
		var lastOK sql.NullInt64
		if err := rows.Scan(&p.ID, &p.DeviceID, &p.DeviceName, &p.Name, &p.Kind, &p.Target,
			&enabled, &lastOK, &p.LastCheckedAt); err != nil {
			return nil, err
		}
		p.Enabled = enabled != 0
		if lastOK.Valid {
			v := lastOK.Int64 != 0
			p.LastOK = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// mcpInventoryKinds lists the device_inventory documents MCP may read. It is
// an allowlist on purpose: this query bypasses the generic store readers, and
// other kinds (for example the per-client traffic snapshot "clients" of
// phase 5) identify devices on the user's network, which must never reach an
// AI client.
var mcpInventoryKinds = map[string]bool{"hardware": true, "netinfo": true}

// MCPInventory returns one device_inventory document of an allowed kind.
func (s *Store) MCPInventory(ctx context.Context, deviceID int64, kind string) ([]byte, int64, bool, error) {
	if !mcpInventoryKinds[kind] {
		return nil, 0, false, fmt.Errorf("store: MCP cannot read inventory kind %q", kind)
	}
	var js string
	var at int64
	err := s.Reader().QueryRowContext(ctx,
		`SELECT json, updated_at FROM device_inventory WHERE device_id = ? AND kind = ?`, deviceID, kind).Scan(&js, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	return []byte(js), at, true, nil
}
