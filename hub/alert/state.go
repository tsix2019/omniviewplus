package alert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

type phase int

const (
	phasePending phase = iota + 1
	phaseFiring
)

// state is the in-memory state of one dedup key. A key without a state is ok.
type state struct {
	phase phase
	since int64        // pending: when the condition first held, Unix ms
	alert *store.Alert // firing: the unresolved row
	// owner identifies the objects the key belongs to, so that a new object
	// that reuses a deleted one's id is told apart. load stamps the states
	// it restores; a state adopted, or restored under a key format load does
	// not parse, has none until the next cycle stamps it (stamped false).
	owner   owner
	stamped bool
}

// owner is the identity of the objects behind a dedup key: their created_at,
// which never changes while they exist. Obj is the device (offline, metric)
// or the probe (probe keys); rule is the metric rule, whose id the key
// embeds, and 0 for keys without a rule id.
type owner struct{ obj, rule int64 }

// owners holds the created_at of every rule, device and probe by id, read
// at load to stamp the restored states.
type owners struct{ rules, devices, probes map[int64]int64 }

func (e *Engine) readOwners(ctx context.Context) (owners, error) {
	o := owners{rules: map[int64]int64{}, devices: map[int64]int64{}, probes: map[int64]int64{}}
	rules, err := e.rules(ctx)
	if err != nil {
		return o, err
	}
	for _, r := range rules {
		o.rules[r.ID] = r.CreatedAt
	}
	devices, err := e.listDevices(ctx)
	if err != nil {
		return o, err
	}
	for _, d := range devices {
		o.devices[d.ID] = d.CreatedAt
	}
	probes, err := e.listProbes(ctx, 0)
	if err != nil {
		return o, err
	}
	for _, p := range probes {
		o.probes[p.ID] = p.CreatedAt
	}
	return o, nil
}

// of returns the owner of a dedup key as the evaluation stamps it (see
// evalMetric, evalOffline and evalProbes). known is false for a key it does
// not parse; alive is false when an object the key names no longer exists.
func (o owners) of(key string) (own owner, known, alive bool) {
	id := func(s string) (int64, bool) {
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil
	}
	if rest, ok := strings.CutPrefix(key, "rule:"); ok { // rule:<rule>:dev:<device>:<label>
		parts := strings.SplitN(rest, ":", 4)
		if len(parts) != 4 || parts[1] != "dev" {
			return owner{}, false, false
		}
		rid, ok1 := id(parts[0])
		did, ok2 := id(parts[2])
		if !ok1 || !ok2 {
			return owner{}, false, false
		}
		rc, rok := o.rules[rid]
		dc, dok := o.devices[did]
		return owner{obj: dc, rule: rc}, true, rok && dok
	}
	if rest, ok := strings.CutPrefix(key, "offline:dev:"); ok {
		did, ok := id(rest)
		if !ok {
			return owner{}, false, false
		}
		dc, dok := o.devices[did]
		return owner{obj: dc}, true, dok
	}
	if rest, ok := strings.CutPrefix(key, "probe:"); ok {
		pid, ok := id(rest)
		if !ok {
			return owner{}, false, false
		}
		pc, pok := o.probes[pid]
		return owner{obj: pc}, true, pok
	}
	return owner{}, false, false
}

// input is one observation of one key in one evaluation cycle.
type input struct {
	key       string
	owner     owner // stamped on a state the key starts
	dev       *store.Device
	rule      *store.AlertRule // supplies duration, repeat and channels
	kind      string
	severity  string
	title     string
	detail    string
	facts     string // encodeFacts of the observation, stored with a new alert
	value     *float64
	breach    bool // the trigger condition holds
	recovered bool // the recovery condition holds
	silenced  bool
}

// step advances the state machine for one key. The caller holds e.mu.
func (e *Engine) step(ctx context.Context, nowMS int64, in input) {
	s := e.states[in.key]
	switch {
	case s == nil:
		if !in.breach {
			return
		}
		if in.rule.DurationSec <= 0 {
			e.fire(ctx, nowMS, in)
			return
		}
		e.states[in.key] = &state{phase: phasePending, since: nowMS, owner: in.owner, stamped: true}
	case s.phase == phasePending:
		if !in.breach {
			delete(e.states, in.key)
			return
		}
		if nowMS-s.since >= int64(in.rule.DurationSec)*1000 {
			e.fire(ctx, nowMS, in)
		}
	case s.phase == phaseFiring:
		if in.recovered {
			e.resolve(ctx, nowMS, in.key, s, in.rule.ChannelIDs, !in.silenced)
			return
		}
		e.renotify(ctx, nowMS, s, in)
	}
}

// fire writes the alert row first; only then does it change memory and notify.
func (e *Engine) fire(ctx context.Context, nowMS int64, in input) {
	a := &store.Alert{
		DeviceID: in.dev.ID, DeviceName: alertDeviceName(in.dev), Key: in.key, Kind: in.kind, Severity: in.severity,
		Title: in.title, Detail: in.detail, Value: in.value, FiredAt: nowMS, Facts: in.facts,
	}
	if in.kind != "probe" {
		ruleID := in.rule.ID
		a.RuleID = &ruleID
	}
	if !in.silenced {
		a.LastNotifiedAt = nowMS
	}
	id, err := e.insertAlert(ctx, a)
	if errors.Is(err, store.ErrConflict) && e.adopt(ctx, in.key) {
		return
	}
	if err != nil {
		slog.Error("alert: insert failed, will retry next cycle", "key", in.key, "err", err)
		return
	}
	a.ID = id
	e.states[in.key] = &state{phase: phaseFiring, alert: a, owner: in.owner, stamped: true}
	e.bus.Publish(stream.TopicAlerts, "alert.fired", toAlertJSON(a))
	if !in.silenced {
		e.n.Send(in.rule.ChannelIDs, e.message(notify.EventFired, a, nowMS))
	}
}

// adopt takes over an unresolved row for key that memory did not know about
// (the insert hit the unique index on firing keys). It neither publishes nor
// notifies: the row already exists, and the following cycles repeat, catch up
// or resolve it as usual. It reports whether a row was adopted.
func (e *Engine) adopt(ctx context.Context, key string) bool {
	firing, err := e.st.ListFiringAlerts(ctx)
	if err != nil {
		return false
	}
	for i := range firing {
		if firing[i].Key == key {
			row := firing[i]
			e.states[key] = &state{phase: phaseFiring, alert: &row}
			slog.Warn("alert: adopted an existing firing alert", "key", key, "id", row.ID)
			return true
		}
	}
	return false
}

// resolve marks the row resolved first; only then does it drop the state and
// notify. A "resolved" notification goes out only for alerts the user was told about.
func (e *Engine) resolve(ctx context.Context, nowMS int64, key string, s *state, channelIDs []int64, notifyUser bool) {
	a := s.alert
	err := e.resolveAlert(ctx, a.Ref(), nowMS)
	if errors.Is(err, store.ErrAlertReplaced) {
		// The row went with its deleted device and another alert took its
		// id. There is nothing left to resolve, and an event under that id
		// would end the other alert in the panel.
		delete(e.states, key)
		return
	}
	if err != nil {
		slog.Error("alert: resolve failed, will retry next cycle", "key", key, "err", err)
		return
	}
	delete(e.states, key)
	a.ResolvedAt = &nowMS
	e.bus.Publish(stream.TopicAlerts, "alert.resolved", toAlertJSON(a))
	if notifyUser && a.LastNotifiedAt > 0 {
		e.n.Send(channelIDs, e.message(notify.EventResolved, a, nowMS))
	}
}

// renotify handles a firing alert that is still firing: the catch-up after a
// silence and the periodic repeat. An acknowledged alert gets neither: a
// user acknowledged it, so it has been seen, even if that happened while
// it was silenced and nothing was ever sent.
func (e *Engine) renotify(ctx context.Context, nowMS int64, s *state, in input) {
	if in.silenced {
		return
	}
	a := s.alert
	var event string
	switch {
	case a.AckedAt != nil:
		return // acknowledged: no catch-up and no repeat
	case a.LastNotifiedAt == 0:
		event = notify.EventFired // fired inside a silence: tell the user once now
	case in.rule.RepeatSec > 0 && nowMS-a.LastNotifiedAt >= int64(in.rule.RepeatSec)*1000:
		event = notify.EventRepeat
	default:
		return
	}
	if err := e.setNotified(ctx, a.Ref(), nowMS); err != nil {
		slog.Error("alert: update last_notified_at failed, will retry next cycle", "key", in.key, "err", err)
		return
	}
	a.LastNotifiedAt = nowMS
	e.n.Send(in.rule.ChannelIDs, e.message(event, a, nowMS))
}

// message builds the notification for an alert. At is the time of this
// notification; the firing time goes into the body. (Signed channels sign
// with the time of each delivery attempt, not with At.)
func (e *Engine) message(event string, a *store.Alert, nowMS int64) notify.Message {
	m := notify.Message{Event: event, Severity: a.Severity, Title: a.Title, Body: a.Detail, Device: a.DeviceName, At: time.UnixMilli(nowMS),
		AlertID: a.ID}
	switch event {
	case notify.EventResolved:
		lasted := (time.Duration(nowMS-a.FiredAt) * time.Millisecond).Round(time.Second)
		m.Body = fmt.Sprintf("Recovered after %s. %s", lasted, a.Detail)
	case notify.EventRepeat:
		m.Body = a.Detail + "\nFiring since " + time.UnixMilli(a.FiredAt).UTC().Format("2006-01-02 15:04:05") + " UTC"
	}
	if a.DeviceID == 0 {
		m.Device = hubDeviceName // an alert of a probe the hub runs itself
	}
	if e.publicURL != "" {
		base := strings.TrimRight(e.publicURL, "/")
		if a.DeviceID != 0 {
			m.URL = base + "/devices/" + strconv.FormatInt(a.DeviceID, 10)
		} else {
			m.URL = base + "/probes" // there is no device page to link to
		}
	}
	return m
}

// alertDeviceName is the device name an alert row carries: empty for an
// alert of a hub-run probe, as when the row is read back from the database
// (device_id NULL), so that live events and the REST API agree.
func alertDeviceName(dev *store.Device) string {
	if dev.ID == 0 {
		return ""
	}
	return dev.Name
}
