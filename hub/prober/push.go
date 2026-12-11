package prober

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/probe"
)

const (
	pushTokenPrefix  = "ovp_hb_"
	pushTokenBodyLen = 43 // 32 random bytes in unpadded base64url (ingest.NewToken)
	pushRateLimit    = 60 // heartbeats per probe ...
	pushRateWindow   = time.Minute
	pushMaxRepeat    = 60 * time.Second // failing results are repeated at least this often
	maxPushMsg       = 200
)

var (
	// ErrUnknownToken means the token belongs to no enabled push probe.
	ErrUnknownToken = errors.New("prober: unknown heartbeat token")
	// ErrRateLimited means the token was used more than 60 times in a minute.
	ErrRateLimited = errors.New("prober: heartbeat rate limit exceeded")
	// errBeatNotStored means the heartbeat's result was dropped (the store
	// did not take it in time, or the request was cancelled).
	errBeatNotStored = errors.New("prober: heartbeat result was not stored")
)

// pushState is what the hub remembers about one push probe. It lives in
// memory only; after a restart it is rebuilt from the probe's last result.
type pushState struct {
	lastBeat     time.Time // last heartbeat, or when the hub started waiting for the first one
	down         bool      // the last heartbeat said status=down
	msg          string
	lastRecorded time.Time // last failing result written; zero while the probe is up
	winStart     time.Time // rate-limit window
	winCount     int
}

func init() {
	kinds["push"] = (*Prober).evalPush
}

func pushWindow(pr *store.Probe) time.Duration {
	return time.Duration(pr.IntervalSec+pr.Params.GraceSec) * time.Second
}

func pushRepeat(pr *store.Probe) time.Duration {
	return min(time.Duration(pr.IntervalSec)*time.Second, pushMaxRepeat)
}

// pushStateLocked returns the state of pr, creating it on first sight. The
// caller holds p.mu.
func (p *Prober) pushStateLocked(pr *store.Probe, now time.Time) *pushState {
	if st, ok := p.state[pr.ID].(*pushState); ok {
		return st
	}
	st := &pushState{lastBeat: now} // never seen a result: a full window starts now
	if pr.LastOK != nil {
		last := time.UnixMilli(pr.LastCheckedAt)
		if *pr.LastOK {
			st.lastBeat = last // successes are only written when a heartbeat arrives
		} else {
			st.lastBeat = last.Add(-pushWindow(pr)) // it was failing: keep failing until a heartbeat
			st.lastRecorded = last
		}
	}
	p.state[pr.ID] = st
	return st
}

// evalPush is called on every tick. It writes a failing result when the
// heartbeat is overdue or the client reported "down", and repeats it while
// that lasts. Passing results are written by Beat.
func (p *Prober) evalPush(_ context.Context, pr *store.Probe, now time.Time) outcome {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.pushStateLocked(pr, now)

	var detail string
	switch {
	case st.down:
		detail = downDetail(st.msg)
	case now.Sub(st.lastBeat) > pushWindow(pr):
		detail = "no heartbeat for " + now.Sub(st.lastBeat).Truncate(time.Second).String()
	default:
		return outcome{}
	}
	if !st.lastRecorded.IsZero() && now.Sub(st.lastRecorded) < pushRepeat(pr) {
		return outcome{}
	}
	st.lastRecorded = now
	return outcome{res: probe.Result{Detail: detail}, record: true}
}

func downDetail(msg string) string {
	if msg == "" {
		return "reported down"
	}
	return "reported down: " + msg
}

// validPushToken reports whether token has the form of a heartbeat token:
// the prefix and 43 base64url characters.
func validPushToken(token string) bool {
	body, ok := strings.CutPrefix(token, pushTokenPrefix)
	if !ok || len(body) != pushTokenBodyLen {
		return false
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// Beat records one heartbeat for the push probe that owns token. down reports
// a failure, with an optional message. The token is never stored or logged:
// it is looked up by its SHA-256 through the unique index on
// probes.push_token_hash, so a request costs one hash and one indexed read.
// An unknown token, a malformed one and the token of a disabled probe all
// give ErrUnknownToken.
func (p *Prober) Beat(ctx context.Context, token string, down bool, msg string) error {
	if !validPushToken(token) {
		return ErrUnknownToken
	}
	pr, err := p.o.Store.ProbeByPushTokenHash(ctx, ingest.HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return ErrUnknownToken
	}
	if err != nil {
		return err
	}
	if pr.Kind != "push" || !pr.Enabled || pr.DeviceID != 0 {
		return ErrUnknownToken
	}
	now := p.o.Clock.Now()
	msg = display.Clean(msg, maxPushMsg) // decision D2: no control or bidi characters

	p.mu.Lock()
	st := p.pushStateLocked(pr, now)
	if now.Sub(st.winStart) >= pushRateWindow {
		st.winStart, st.winCount = now, 0
	}
	if st.winCount >= pushRateLimit {
		p.mu.Unlock()
		return ErrRateLimited
	}
	st.winCount++ // every attempt counts, stored or not
	p.mu.Unlock()

	res := probe.Result{OK: true, Detail: "heartbeat received"}
	if down {
		res = probe.Result{Detail: downDetail(msg)}
	}
	// The store is written without p.mu held (it may take up to
	// writeTimeout); the state moves on only once the result is stored.
	if !p.record(ctx, pr.ID, res, now) {
		return errBeatNotStored
	}
	p.mu.Lock()
	st = p.pushStateLocked(pr, now) // the probe may have been dropped meanwhile
	st.lastBeat, st.down, st.msg = now, down, msg
	st.lastRecorded = time.Time{}
	if down {
		st.lastRecorded = now
	}
	p.mu.Unlock()
	return nil
}
