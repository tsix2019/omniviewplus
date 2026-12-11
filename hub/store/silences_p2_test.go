package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestRecurringSilenceRoundTrip(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()

	weekly := Silence{ScopeType: "probe", ScopeValue: "12", StartsAt: 1000, EndsAt: 0, Reason: "backup window",
		CreatedBy: "alice", CreatedAt: 900, Recur: "weekly", Weekdays: 0b1000001, StartMinute: 23 * 60, DurationMin: 120, TZ: "Asia/Shanghai"}
	id, err := st.CreateSilence(ctx, &weekly)
	if err != nil {
		t.Fatal(err)
	}
	oneShot := Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200, CreatedBy: "bob", CreatedAt: 90}
	id2, err := st.CreateSilence(ctx, &oneShot)
	if err != nil {
		t.Fatal(err)
	}

	list, err := st.ListSilences(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListSilences = %d items, %v", len(list), err)
	}
	weekly.ID = id
	if list[1] != weekly {
		t.Errorf("weekly silence = %+v\nwant %+v", list[1], weekly)
	}
	oneShot.ID, oneShot.TZ = id2, "UTC"
	if list[0] != oneShot {
		t.Errorf("one-shot silence = %+v\nwant %+v", list[0], oneShot)
	}
}

func TestAlertWithoutDevice(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()

	id, err := st.InsertAlert(ctx, &Alert{Key: "probe:9", Kind: "probe", Severity: "critical",
		Title: "cert @ hub", Detail: "tls probe failed", FiredAt: 5000, LastNotifiedAt: 5000})
	if err != nil {
		t.Fatalf("InsertAlert without a device: %v", err)
	}
	var dev sql.NullInt64
	if err := st.Reader().QueryRow(`SELECT device_id FROM alerts WHERE id = ?`, id).Scan(&dev); err != nil || dev.Valid {
		t.Fatalf("device_id = %v (err %v), want NULL", dev, err)
	}
	firing, err := st.ListFiringAlerts(ctx)
	if err != nil || len(firing) != 1 {
		t.Fatalf("ListFiringAlerts = %d items, %v", len(firing), err)
	}
	if a := firing[0]; a.ID != id || a.DeviceID != 0 || a.DeviceName != "" || a.Key != "probe:9" {
		t.Errorf("alert = %+v", a)
	}

	// Alerts of devices are unchanged.
	dev7 := mustDevice(t, st, "web-1")
	if _, err := st.InsertAlert(ctx, &Alert{DeviceID: dev7, Key: "offline:dev:1", Kind: "offline", Severity: "critical",
		Title: "t", Detail: "d", FiredAt: 6000}); err != nil {
		t.Fatal(err)
	}
	firing, _ = st.ListFiringAlerts(ctx)
	if len(firing) != 2 || firing[1].DeviceID != dev7 || firing[1].DeviceName != "web-1" {
		t.Errorf("device alert = %+v", firing)
	}
}

// A second firing alert of the same hub probe is still a conflict: the NULL
// device does not escape the alerts_firing unique index.
func TestAlertWithoutDeviceConflict(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	a := Alert{Key: "probe:9", Kind: "probe", Severity: "critical", Title: "cert @ hub", Detail: "d", FiredAt: 5000}
	if _, err := st.InsertAlert(ctx, &a); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertAlert(ctx, &a); !errors.Is(err, ErrConflict) {
		t.Fatalf("second firing hub-probe alert: %v, want ErrConflict", err)
	}
}

// probe and device ids are reused by SQLite after the row with the highest id
// is deleted, so the silences scoped to a deleted probe or device go with it:
// a recurring silence never ends and would mute the newcomer.
func TestDeleteProbeDeletesItsSilences(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "web-1")
	newProbe := func() int64 {
		t.Helper()
		id, err := st.CreateProbe(ctx, Probe{DeviceID: dev, Name: "api", Kind: "tcp", Target: "127.0.0.1:80",
			IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, t0)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := newProbe()
	other := newProbe()
	for _, sl := range []Silence{
		{ScopeType: "probe", ScopeValue: strconv.FormatInt(id, 10), Recur: "daily", StartMinute: 60, DurationMin: 60},
		{ScopeType: "probe", ScopeValue: strconv.FormatInt(other, 10), Recur: "daily", StartMinute: 60, DurationMin: 60},
		{ScopeType: "device", ScopeValue: strconv.FormatInt(id, 10), StartsAt: 1, EndsAt: 2},
	} {
		sl.CreatedBy, sl.CreatedAt = "alice", t0
		if _, err := st.CreateSilence(ctx, &sl); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.DeleteProbe(ctx, other); err != nil {
		t.Fatal(err)
	}
	if again := newProbe(); again != other {
		t.Fatalf("new probe id = %d, want the reused id %d", again, other)
	}
	list, err := st.ListSilences(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := silenceScopes(list), "device:"+strconv.FormatInt(id, 10)+" probe:"+strconv.FormatInt(id, 10); got != want {
		t.Fatalf("silences after deleting probe %d: %s, want %s", other, got, want)
	}
}

func TestDeleteDeviceDeletesItsSilences(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	keep := mustDevice(t, st, "db-1")
	dev := mustDevice(t, st, "web-1")
	probe, err := st.CreateProbe(ctx, Probe{DeviceID: dev, Name: "api", Kind: "tcp", Target: "127.0.0.1:80",
		IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, sl := range []Silence{
		{ScopeType: "device", ScopeValue: strconv.FormatInt(dev, 10), Recur: "weekly", Weekdays: 1, StartMinute: 0, DurationMin: 60},
		{ScopeType: "device", ScopeValue: strconv.FormatInt(keep, 10), Recur: "weekly", Weekdays: 1, StartMinute: 0, DurationMin: 60},
		// The device's probes go with it (ON DELETE CASCADE), and so do their silences.
		{ScopeType: "probe", ScopeValue: strconv.FormatInt(probe, 10), Recur: "daily", StartMinute: 0, DurationMin: 60},
		{ScopeType: "group", ScopeValue: strconv.FormatInt(dev, 10), StartsAt: 1, EndsAt: 2},
	} {
		sl.CreatedBy, sl.CreatedAt = "alice", t0
		if _, err := st.CreateSilence(ctx, &sl); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.DeleteDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	if again := mustDevice(t, st, "web-2"); again != dev {
		t.Fatalf("new device id = %d, want the reused id %d", again, dev)
	}
	list, err := st.ListSilences(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := silenceScopes(list), "group:"+strconv.FormatInt(dev, 10)+" device:"+strconv.FormatInt(keep, 10); got != want {
		t.Fatalf("silences after deleting device %d: %s, want %s", dev, got, want)
	}
}

// silenceScopes lists the scopes of silences as "type:value", newest first.
func silenceScopes(list []Silence) string {
	out := make([]string, len(list))
	for i, sl := range list {
		out[i] = sl.ScopeType + ":" + sl.ScopeValue
	}
	return strings.Join(out, " ")
}
