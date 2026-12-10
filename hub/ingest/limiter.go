package ingest

import "time"

type frameKind int

const (
	kindReport frameKind = iota
	kindHardware
	kindNetInfo
	numKinds
)

// limits configures the per-connection rate limits.
type limits struct {
	reportEvery   time.Duration // one Report token is added this often
	reportBurst   int
	hardwareEvery time.Duration
	hardwareBurst int
	netInfoEvery  time.Duration
	netInfoBurst  int
	grace         time.Duration // continuous over-limit time before the peer is kicked
	quiet         time.Duration // a pause this long between rejected frames ends a streak
}

func defaultLimits() limits {
	return limits{
		reportEvery: 500 * time.Millisecond, reportBurst: 600, // 2 per second; burst fits a reconnect backfill
		hardwareEvery: 30 * time.Second, hardwareBurst: 2, // 2 per minute
		netInfoEvery: 15 * time.Second, netInfoBurst: 4, // 4 per minute
		grace: 30 * time.Second,
		quiet: 5 * time.Second,
	}
}

// bucket is a token bucket with integer arithmetic.
type bucket struct {
	tokens, burst int
	every         time.Duration
	last          time.Time // up to when refills have been credited
}

func (b *bucket) allow(now time.Time) bool {
	if now.Before(b.last) {
		// The clock went backwards: credit nothing and re-anchor so the
		// bucket neither stalls until the old time nor refills spuriously.
		b.last = now
	} else if b.every > 0 {
		if el := now.Sub(b.last); el >= b.every {
			n := int64(el / b.every)
			if n >= int64(b.burst-b.tokens) {
				b.tokens, b.last = b.burst, now
			} else {
				b.tokens += int(n)
				b.last = b.last.Add(time.Duration(n) * b.every)
			}
		}
	}
	if b.tokens <= 0 {
		return false
	}
	b.tokens--
	return true
}

// limiter holds the buckets of one connection. It is used by the
// connection's read loop only and needs no locking.
type limiter struct {
	l         limits
	buckets   [numKinds]bucket
	firstOver time.Time // start of the current over-limit streak
	lastOver  time.Time // most recent rejected frame
}

func newLimiter(l limits, now time.Time) *limiter {
	m := &limiter{l: l}
	m.buckets[kindReport] = bucket{tokens: l.reportBurst, burst: l.reportBurst, every: l.reportEvery, last: now}
	m.buckets[kindHardware] = bucket{tokens: l.hardwareBurst, burst: l.hardwareBurst, every: l.hardwareEvery, last: now}
	m.buckets[kindNetInfo] = bucket{tokens: l.netInfoBurst, burst: l.netInfoBurst, every: l.netInfoEvery, last: now}
	return m
}

// allow reports whether a frame of kind k may be processed now. kick is true
// once frames have been rejected continuously for the grace period.
func (m *limiter) allow(k frameKind, now time.Time) (ok bool, kick bool) {
	if m.buckets[k].allow(now) {
		return true, false
	}
	if m.lastOver.IsZero() || now.Sub(m.lastOver) > m.l.quiet || now.Before(m.lastOver) {
		m.firstOver = now
	}
	m.lastOver = now
	return false, now.Sub(m.firstOver) >= m.l.grace
}
