package report

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const hourMS = int64(3_600_000)

// fixture describes the data written by seedFixture (the hand-worked example
// of Task 9).
type fixture struct {
	web, db, edge    int64     // web-1 and db-1 (group "prod"), edge-1 (group "edge")
	start, end, prev int64     // the week [start, end) = 2027-02-22..28 UTC, and [prev, start) the week before
	now              time.Time // Monday 2027-03-01 09:00 UTC
}

// openStore opens an empty store whose clock reads 2027-02-01 00:00 UTC.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"),
		clock.NewFake(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// fxExec runs one statement through the single writer and returns the last insert id.
func fxExec(t *testing.T, st *store.Store, query string, args ...any) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return id
}

type fxPoint struct {
	ts       int64
	avg, max float64
}

// seedFixture writes the data of the hand-worked example into st, which must
// not contain devices yet (an empty store or a fresh hubtest environment).
func seedFixture(t *testing.T, st *store.Store) fixture {
	t.Helper()
	ctx := context.Background()
	end := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	f := fixture{end: end, start: end - 7*24*hourMS, prev: end - 14*24*hourMS, now: time.UnixMilli(end + 9*hourMS)}
	start, prev, h := f.start, f.prev, hourMS

	device := func(name, group string) int64 {
		id, err := st.CreateDevice(ctx, name, group, "hash-"+name, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.web, f.db, f.edge = device("web-1", "prod"), device("db-1", "prod"), device("edge-1", "edge")
	fxExec(t, st, `UPDATE devices SET created_at = ? WHERE id IN (?, ?)`, end-28*24*h, f.web, f.db)
	fxExec(t, st, `UPDATE devices SET created_at = ? WHERE id = ?`, end+h, f.edge) // enrolled after the period
	// web-1 and db-1 have connected (the status page shows no availability
	// for a device that never did); last_seen is read at generation time.
	fxExec(t, st, `UPDATE devices SET last_seen = ? WHERE id IN (?, ?)`, end+8*h, f.web, f.db)

	series := func(dev int64, metric, label string, points ...fxPoint) {
		id := fxExec(t, st, `INSERT INTO series (device_id, metric, label, last_ts) VALUES (?, ?, ?, ?)`, dev, metric, label, end)
		for _, p := range points {
			fxExec(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, ?, ?, 60)`, id, p.ts, p.avg, p.max)
		}
	}
	series(f.web, "cpu.usage", "",
		fxPoint{prev + h, 20, 30}, fxPoint{prev + 2*h, 20, 25},
		fxPoint{start + h, 10, 15}, fxPoint{start + 2*h, 20, 35}, fxPoint{start + 3*h, 30, 50}, fxPoint{start + 4*h, 40, 45})
	series(f.web, "mem.usage", "", fxPoint{start + h, 33.3, 34}, fxPoint{start + 2*h, 33.4, 35}, fxPoint{start + 3*h, 33.4, 36.004})
	series(f.web, "disk.usage", "/", fxPoint{prev + h, 50, 52}, fxPoint{start + h, 50, 55}, fxPoint{start + 2*h, 60, 70})
	series(f.web, "disk.usage", "/data", fxPoint{prev + h, 79, 80}, fxPoint{start + h, 80, 81}, fxPoint{start + 2*h, 82, 90})
	var growing []fxPoint // db-1 /var grows by one point per day and stands at 90 at the end of the period
	for k := int64(72); k >= 1; k-- {
		v := 90 - float64(k)/24
		growing = append(growing, fxPoint{end - k*h, v, v})
	}
	series(f.db, "disk.usage", "/var", growing...)

	alert := func(dev any, key, kind, severity string, fired, resolved int64) {
		fxExec(t, st, `INSERT INTO alerts (device_id, "key", kind, severity, title, detail, fired_at, resolved_at)
			VALUES (?, ?, ?, ?, 'title', 'detail', ?, ?)`, dev, key, kind, severity, fired, resolved)
	}
	alert(f.web, fmt.Sprintf("offline:dev:%d", f.web), "offline", "critical", start+24*h, start+30*h) // offline 6 h
	alert(f.web, "a1", "metric", "warning", start+48*h, start+49*h)
	alert(f.web, "a2", "metric", "warning", start+72*h, start+73*h)
	alert(f.web, "a3", "metric", "warning", start-h, start-h+1) // the week before
	alert(f.db, "a4", "metric", "info", start+120*h, start+121*h)
	alert(nil, "a5", "probe", "warning", start+96*h, start+97*h) // a hub-run probe: device_id NULL

	probe := func(id int64, dev any, name, kind string, daysLeft float64) {
		runner := "agent"
		if dev == nil {
			runner = "hub"
		}
		fxExec(t, st, `INSERT INTO probes (id, device_id, name, kind, target, created_at, runner, last_value)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?)`, id, dev, name, kind, name, runner, daysLeft)
	}
	probe(10, f.db, "db cert", "tls", 12.34)
	probe(11, f.db, "example.org", "domain", 45) // more than 30 days left
	probe(12, nil, "example.com", "domain", 3)
	probe(13, f.edge, "edge cert", "tls", 5)

	fxExec(t, st, `INSERT INTO traffic_plans (device_id, cycle_kind, anchor_at, quota_bytes, direction, updated_at)
		VALUES (?, 'monthly', 0, ?, 'both', 1)`, f.db, int64(1)<<40)
	fxExec(t, st, `INSERT INTO traffic_usage (device_id, cycle_start, rx, tx) VALUES (?, ?, 1, 1)`, f.db, end-28*24*h)
	fxExec(t, st, `INSERT INTO traffic_usage (device_id, cycle_start, rx, tx) VALUES (?, ?, ?, ?)`, f.db, end, int64(300)<<30, int64(100)<<30)
	return f
}
