package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"sync"
	"time"

	pmetrics "github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	pendingMax         = 200000 // cap of each in-memory buffer
	maxSeriesPerDevice = 2000   // series of a device, per-client series not counted

	// maxClientSeriesPerDevice caps the per-client (client.*) series of a
	// device separately (phase 5 preflight C1): each router client MAC
	// takes four series, and randomised MACs churn, so sharing the general
	// cap could silently drop a router's new ordinary series. 1024 is 256
	// MACs, four times the clients one report carries.
	maxClientSeriesPerDevice = 1024
)

type SamplePoint struct {
	DeviceID int64
	Metric   string
	Label    string
	TS       int64 // Unix milliseconds
	Value    float64
}

type Latest struct {
	Metric, Label string
	TS            int64
	Value         float64
}

type seriesKey struct{ metric, label string }

type seriesEntry struct {
	id    int64
	ts    int64
	value float64
}

type probeRow struct {
	deviceID, probeID, ts int64 // deviceID 0: reported by the hub itself
	ok                    bool
	latencyMS             uint32
	detail                string
	value                 sql.NullFloat64
}

// batch buffers samples, probe results and last-seen updates between commits
// and owns the in-memory series cache.
type batch struct {
	mu        sync.Mutex
	samples   []SamplePoint
	probes    []probeRow
	touch     map[int64]int64 // device id -> newest last_seen
	paused    bool
	overflow  uint64 // points dropped because a buffer was full
	dirtyMin  int64  // smallest raw timestamp committed since TakeRawDirtyMin; 0 = none
	lastFlush time.Time

	cmu   sync.RWMutex
	cache map[int64]map[seriesKey]*seriesEntry // device id -> series
}

func (s *Store) initBatch(ctx context.Context) error {
	b := &s.b
	b.touch = make(map[int64]int64)
	b.cache = make(map[int64]map[seriesKey]*seriesEntry)
	b.lastFlush = s.clk.Now()
	rows, err := s.r.QueryContext(ctx, `SELECT id, device_id, metric, label, last_ts, last_value FROM series`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var dev int64
		var k seriesKey
		e := &seriesEntry{}
		if err := rows.Scan(&e.id, &dev, &k.metric, &k.label, &e.ts, &e.value); err != nil {
			return err
		}
		if b.cache[dev] == nil {
			b.cache[dev] = make(map[seriesKey]*seriesEntry)
		}
		b.cache[dev][k] = e
	}
	return rows.Err()
}

// AppendSamples queues points for the next batch commit.
func (s *Store) AppendSamples(points []SamplePoint) {
	if len(points) == 0 {
		return
	}
	b := &s.b
	b.mu.Lock()
	if len(b.samples)+len(points) > pendingMax {
		b.overflow += uint64(len(points))
		b.mu.Unlock()
		return
	}
	b.samples = append(b.samples, points...)
	full := len(b.samples) >= batchMax
	b.mu.Unlock()
	if full {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// TouchDevice records that a device was seen; it is written with the next batch.
func (s *Store) TouchDevice(id int64, tsMS int64) {
	b := &s.b
	b.mu.Lock()
	if tsMS > b.touch[id] {
		b.touch[id] = tsMS
	}
	b.mu.Unlock()
}

// Flush commits everything that is buffered right now.
func (s *Store) Flush(ctx context.Context) error {
	return s.submit(ctx, writeOp{flush: true})
}

// SetSampleWritesPaused is the disk guard switch: while paused, sample and
// probe-result batches are discarded but last_seen keeps being updated.
func (s *Store) SetSampleWritesPaused(paused bool) {
	s.b.mu.Lock()
	s.b.paused = paused
	s.b.mu.Unlock()
}

func (s *Store) SampleWritesPaused() bool {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	return s.b.paused
}

// TakeRawDirtyMin returns the smallest sample timestamp committed to
// samples_raw since the previous call and resets the mark.
func (s *Store) TakeRawDirtyMin() (tsMS int64, ok bool) {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	tsMS, s.b.dirtyMin = s.b.dirtyMin, 0
	return tsMS, tsMS != 0
}

// ForgetDevice drops the cached series of a device. Code that deletes a
// device calls it after the delete has been committed.
func (s *Store) ForgetDevice(deviceID int64) {
	s.b.cmu.Lock()
	delete(s.b.cache, deviceID)
	s.b.cmu.Unlock()
}

// LatestValue reads the newest committed value of one series from memory.
// Per-client series are never returned here; see ClientLatest.
func (s *Store) LatestValue(deviceID int64, metric, label string) (Latest, bool) {
	if pmetrics.IsClient(metric) {
		return Latest{}, false
	}
	s.b.cmu.RLock()
	defer s.b.cmu.RUnlock()
	e := s.b.cache[deviceID][seriesKey{metric, label}]
	if e == nil || e.ts == 0 {
		return Latest{}, false
	}
	return Latest{Metric: metric, Label: label, TS: e.ts, Value: e.value}, true
}

// LatestLabels reads the newest committed value of every label of a metric.
// Per-client metrics give nothing; see ClientLatest.
func (s *Store) LatestLabels(deviceID int64, metric string) []Latest {
	if pmetrics.IsClient(metric) {
		return nil
	}
	s.b.cmu.RLock()
	var out []Latest
	for k, e := range s.b.cache[deviceID] {
		if k.metric == metric && e.ts != 0 {
			out = append(out, Latest{Metric: metric, Label: k.label, TS: e.ts, Value: e.value})
		}
	}
	s.b.cmu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// LatestByDevice reads the newest value of every series of a device from
// the database, except per-client series (see ClientLatest).
func (s *Store) LatestByDevice(ctx context.Context, deviceID int64) ([]Latest, error) {
	rows, err := s.r.QueryContext(ctx,
		`SELECT metric, label, last_ts, last_value FROM series
		 WHERE device_id = ? AND last_ts > 0 AND `+notClientSQL+` ORDER BY metric, label`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Latest
	for rows.Next() {
		var l Latest
		if err := rows.Scan(&l.Metric, &l.Label, &l.TS, &l.Value); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

type devKey struct {
	dev int64
	key seriesKey
}

// seriesBatch is what one commit does to one series.
type seriesBatch struct {
	id    int64 // 0 = not resolved yet
	ts    int64 // newest timestamp in this batch
	value float64
	skip  bool
}

type cacheUpdate struct {
	devKey
	id    int64
	ts    int64 // the series row's last_ts and last_value after the update
	value float64
}

type commitResult struct {
	loaded    map[int64]map[seriesKey]*seriesEntry // devices whose series were read from the database
	updates   []cacheUpdate
	evict     []devKey
	minTS     int64
	overLimit int
	// overClientLimit counts new per-client series dropped by
	// maxClientSeriesPerDevice.
	overClientLimit int
}

// seriesCount is how many series of a device a commit counts against the
// two per-device caps: per-client series and all the others.
type seriesCount struct{ client, other int }

func countSeries(m map[seriesKey]*seriesEntry) *seriesCount {
	c := &seriesCount{}
	for k := range m {
		if pmetrics.IsClient(k.metric) {
			c.client++
		} else {
			c.other++
		}
	}
	return c
}

// flush commits the buffered rows in one transaction. Without force it only
// does so when 5000 samples are waiting or one second has passed since the
// last commit. It runs on the writer goroutine.
func (s *Store) flush(force bool) error {
	b := &s.b
	now := s.clk.Now()
	b.mu.Lock()
	pending := len(b.samples) + len(b.probes) + len(b.touch)
	due := force || len(b.samples) >= batchMax || now.Sub(b.lastFlush) >= flushInterval
	if pending == 0 || !due {
		b.mu.Unlock()
		return nil
	}
	samples, probes, touch := b.samples, b.probes, b.touch
	b.samples, b.probes, b.touch = nil, nil, make(map[int64]int64)
	paused, overflow := b.paused, b.overflow
	b.overflow = 0
	b.lastFlush = now
	b.mu.Unlock()

	if overflow > 0 {
		s.log.Warn("store: write buffer full, points dropped", "count", overflow)
	}
	if paused {
		samples, probes = nil, nil
	}

	var res commitResult
	err := s.runTx(context.Background(), func(tx *sql.Tx) error {
		res = commitResult{}
		if err := commitTouch(tx, touch); err != nil {
			return err
		}
		if err := s.commitSamples(tx, samples, &res); err != nil {
			return err
		}
		return commitProbes(tx, probes)
	})
	if err != nil {
		s.log.Error("store: batch commit failed, batch dropped", "err", err,
			"samples", len(samples), "probe_results", len(probes))
		return err
	}
	s.applyCommit(res)
	return nil
}

func commitTouch(tx *sql.Tx, touch map[int64]int64) error {
	if len(touch) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`UPDATE devices SET last_seen = MAX(last_seen, ?) WHERE id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for id, ts := range touch {
		if _, err := stmt.Exec(ts, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) commitSamples(tx *sql.Tx, pts []SamplePoint, res *commitResult) error {
	if len(pts) == 0 {
		return nil
	}
	aggs := make(map[devKey]*seriesBatch)
	var order []devKey
	known := make(map[int64]map[seriesKey]*seriesEntry)
	counts := make(map[int64]*seriesCount) // filled when a device gets its first new series

	// Pass 1: resolve each distinct series and find its newest point.
	for i := range pts {
		p := &pts[i]
		k := devKey{p.DeviceID, seriesKey{p.Metric, p.Label}}
		if a := aggs[k]; a != nil {
			if p.TS >= a.ts {
				a.ts, a.value = p.TS, p.Value
			}
			continue
		}
		m, ok := known[k.dev]
		if !ok {
			var err error
			if m, err = s.knownSeries(tx, k.dev, res); err != nil {
				return err
			}
			known[k.dev] = m
		}
		a := &seriesBatch{ts: p.TS, value: p.Value}
		if e := m[k.key]; e != nil {
			a.id = e.id
		} else {
			c := counts[k.dev]
			if c == nil {
				c = countSeries(m)
				counts[k.dev] = c
			}
			switch {
			case pmetrics.IsClient(k.key.metric) && c.client >= maxClientSeriesPerDevice:
				a.skip = true
				res.overClientLimit++
			case pmetrics.IsClient(k.key.metric):
				c.client++
			case c.other >= maxSeriesPerDevice:
				a.skip = true
				res.overLimit++
			default:
				c.other++
			}
		}
		aggs[k] = a
		order = append(order, k)
	}

	// Pass 2: create missing series and move last_ts/last_value forward.
	// Series ids are reused (no AUTOINCREMENT), so the update matches the
	// full key: a stale cached id then matches nothing instead of the series
	// that now owns the id.
	upd, err := tx.Prepare(`UPDATE series SET
		last_value = CASE WHEN ?1 >= last_ts THEN ?2 ELSE last_value END,
		last_ts = MAX(last_ts, ?1)
		WHERE id = ?3 AND device_id = ?4 AND metric = ?5 AND label = ?6
		RETURNING last_ts, last_value`)
	if err != nil {
		return err
	}
	defer upd.Close()
	advance := func(k devKey, a *seriesBatch) (u cacheUpdate, ok bool, err error) {
		u = cacheUpdate{devKey: k, id: a.id}
		err = upd.QueryRow(a.ts, a.value, a.id, k.dev, k.key.metric, k.key.label).Scan(&u.ts, &u.value)
		if errors.Is(err, sql.ErrNoRows) {
			return u, false, nil
		}
		return u, err == nil, err
	}
	for _, k := range order {
		a := aggs[k]
		if a.skip {
			continue
		}
		var u cacheUpdate
		ok := false
		if a.id != 0 {
			if u, ok, err = advance(k, a); err != nil {
				return err
			}
			if !ok {
				// The cached series was deleted behind the cache's back.
				res.evict = append(res.evict, k)
			}
		}
		if !ok {
			if a.id, err = resolveSeries(tx, k); err != nil {
				return err
			}
			if a.id == 0 { // the device does not exist
				a.skip = true
				continue
			}
			if u, ok, err = advance(k, a); err != nil {
				return err
			}
			if !ok {
				return errors.New("store: series vanished inside the batch transaction")
			}
		}
		res.updates = append(res.updates, u)
	}

	// Pass 3: insert the points.
	ins, err := tx.Prepare(`INSERT OR REPLACE INTO samples_raw(series_id, ts, value) VALUES(?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for i := range pts {
		p := &pts[i]
		a := aggs[devKey{p.DeviceID, seriesKey{p.Metric, p.Label}}]
		if a.skip {
			continue
		}
		if _, err := ins.Exec(a.id, p.TS, p.Value); err != nil {
			return err
		}
		if res.minTS == 0 || p.TS < res.minTS {
			res.minTS = p.TS
		}
	}
	return nil
}

// knownSeries returns the cached series of a device. A device without a
// cache entry (first seen, or dropped by ForgetDevice) gets all its existing
// series loaded from the database, so the per-device cap counts them and an
// existing series is not mistaken for a new one; the loaded entries reach
// the shared cache only when the batch commits. Inner cache maps are only
// changed on the writer goroutine, so the caller may read the returned map
// without holding cmu.
func (s *Store) knownSeries(tx *sql.Tx, dev int64, res *commitResult) (map[seriesKey]*seriesEntry, error) {
	s.b.cmu.RLock()
	m := s.b.cache[dev]
	s.b.cmu.RUnlock()
	if m != nil {
		return m, nil
	}
	rows, err := tx.Query(`SELECT id, metric, label, last_ts, last_value FROM series WHERE device_id = ?`, dev)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m = make(map[seriesKey]*seriesEntry)
	for rows.Next() {
		var k seriesKey
		e := &seriesEntry{}
		if err := rows.Scan(&e.id, &k.metric, &k.label, &e.ts, &e.value); err != nil {
			return nil, err
		}
		m[k] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if res.loaded == nil {
		res.loaded = make(map[int64]map[seriesKey]*seriesEntry)
	}
	res.loaded[dev] = m
	return m, nil
}

// resolveSeries returns the id of a series, creating it if needed, or 0 if
// its device does not exist.
func resolveSeries(tx *sql.Tx, k devKey) (int64, error) {
	// The WHERE EXISTS guard keeps samples of deleted devices from failing
	// the whole batch on the foreign key.
	if _, err := tx.Exec(`INSERT INTO series(device_id, metric, label)
		SELECT ?1, ?2, ?3 WHERE EXISTS (SELECT 1 FROM devices WHERE id = ?1)
		ON CONFLICT(device_id, metric, label) DO NOTHING`, k.dev, k.key.metric, k.key.label); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM series WHERE device_id = ? AND metric = ? AND label = ?`,
		k.dev, k.key.metric, k.key.label).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func commitProbes(tx *sql.Tx, rows []probeRow) error {
	if len(rows) == 0 {
		return nil
	}
	// Both statements check that the probe belongs to the reporter: a device,
	// or the hub (device_id NULL, reporter 0).
	ins, err := tx.Prepare(`INSERT OR REPLACE INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail, value)
		SELECT ?1, ?2, ?3, ?4, ?5, ?7
		WHERE EXISTS (SELECT 1 FROM probes WHERE id = ?1 AND COALESCE(device_id, 0) = ?6)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	upd, err := tx.Prepare(`UPDATE probes SET last_ok = ?1, last_checked_at = ?2, last_value = ?5
		WHERE id = ?3 AND COALESCE(device_id, 0) = ?4 AND last_checked_at <= ?2`)
	if err != nil {
		return err
	}
	defer upd.Close()
	for _, r := range rows {
		if _, err := ins.Exec(r.probeID, r.ts, r.ok, int64(r.latencyMS), r.detail, r.deviceID, r.value); err != nil {
			return err
		}
		if _, err := upd.Exec(r.ok, r.ts, r.probeID, r.deviceID, r.value); err != nil {
			return err
		}
	}
	return nil
}

// applyCommit publishes a committed batch to the in-memory cache.
func (s *Store) applyCommit(res commitResult) {
	b := &s.b
	b.cmu.Lock()
	for dev, m := range res.loaded {
		if b.cache[dev] == nil {
			b.cache[dev] = m
		}
	}
	for _, k := range res.evict {
		delete(b.cache[k.dev], k.key)
	}
	for _, u := range res.updates {
		// A device's map is only ever created complete (initBatch or
		// knownSeries). If ForgetDevice dropped it during this commit, leave
		// it absent so the next batch reloads the device from the database.
		m := b.cache[u.dev]
		if m == nil {
			continue
		}
		e := m[u.key]
		if e == nil {
			e = &seriesEntry{}
			m[u.key] = e
		}
		// u carries the row's values after the update, which never move back.
		e.id, e.ts, e.value = u.id, u.ts, u.value
	}
	for dev := range res.loaded {
		if m, ok := b.cache[dev]; ok && len(m) == 0 {
			delete(b.cache, dev) // e.g. samples of a device that does not exist
		}
	}
	b.cmu.Unlock()

	if res.overLimit > 0 {
		s.log.Warn("store: per-device series limit reached, new series dropped",
			"limit", maxSeriesPerDevice, "series", res.overLimit)
	}
	if res.overClientLimit > 0 {
		s.log.Warn("store: per-device client series limit reached, new client series dropped",
			"limit", maxClientSeriesPerDevice, "series", res.overClientLimit)
	}
	if res.minTS != 0 {
		b.mu.Lock()
		if b.dirtyMin == 0 || res.minTS < b.dirtyMin {
			b.dirtyMin = res.minTS
		}
		b.mu.Unlock()
	}
}
