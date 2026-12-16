package maintenance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	minuteMS = int64(60_000)
	hourMS   = int64(3_600_000)

	tickEvery      = time.Minute
	retentionEvery = 5 * time.Minute
	retentionBatch = 20000

	// maxLateMS is the oldest report ingest accepts (age_ms limit), so no
	// sample can arrive later than this.
	maxLateMS = hourMS

	// Catch-up after downtime is split into windows of at most this much
	// source data, one transaction each, so the writer is never held long.
	rawWindowMS    = hourMS      // raw -> 1m
	hourlyWindowMS = 24 * hourMS // 1m -> 1h and probe results -> 1h

	// Sample writes resume once free space is back above MinFreeMB by a
	// tenth of it, and by at least resumeMarginMB, so that the guard does
	// not flap around the threshold.
	resumeMarginMB = 50

	// backupRetryDelay spaces out attempts after a failed scheduled backup
	// (capped at BackupInterval), so a broken backup directory does not
	// cost a full snapshot every minute.
	backupRetryDelay = 15 * time.Minute

	keyRollup1m     = "maint.rollup_1m"
	keyRollup1h     = "maint.rollup_1h"
	keyRollupProbes = "maint.rollup_probe_1h"
)

type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Logger *slog.Logger // nil = slog.Default()

	DataDir   string
	MinFreeMB int // 0 disables the disk guard
	FreeBytes func(dir string) (uint64, error)

	// A retention of 0 keeps that data forever.
	RetentionRaw, RetentionM1, RetentionH1, RetentionAlerts, RetentionAudit time.Duration
	// RetentionClients is the separate retention of per-client router
	// traffic (client.* series and the clients snapshot); 0 skips the step.
	RetentionClients time.Duration

	BackupDir      string
	BackupInterval time.Duration // 0 disables scheduled backups
	BackupKeep     int
}

type rollupFunc func(ctx context.Context, fromMS, toMS int64) error

// Runner owns the periodic maintenance work. Tick is not safe for concurrent
// use; Run calls it from a single goroutine, so rounds never overlap.
type Runner struct {
	o   Options
	log *slog.Logger

	// The store rollups, replaceable in tests.
	rollRaw, roll1m, rollProbes rollupFunc

	started       bool  // false until a Tick has completed all rollups
	dirty         int64 // earliest raw timestamp still to be rolled up; 0 = none
	lastRetention time.Time
	lastBackup    time.Time
	backupRetryAt time.Time // no scheduled backup before this after a failure

	firstRollup     chan struct{} // closed once the first Tick has run its rollups
	firstRollupOnce sync.Once
}

func New(o Options) *Runner {
	if o.FreeBytes == nil {
		o.FreeBytes = DiskFree
	}
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Runner{
		o: o, log: log,
		rollRaw: o.Store.RollupRawTo1m, roll1m: o.Store.Rollup1mTo1h, rollProbes: o.Store.RollupProbesTo1h,
		firstRollup: make(chan struct{}),
	}
}

// FirstRollup is closed once the first Tick has run its rollups, whether
// they succeeded or not. Readers of the rollup watermarks (the report
// scheduler) wait for it after a start, so that they do not judge by the
// watermark left from before a downtime.
func (r *Runner) FirstRollup() <-chan struct{} { return r.firstRollup }

// Run ticks once right away (this is the catch-up after a restart) and then
// once a minute until ctx is done. A Tick that takes longer than a minute
// delays the next one; missed ticks are dropped, never run concurrently.
func (r *Runner) Run(ctx context.Context) {
	t := r.o.Clock.NewTicker(tickEvery)
	defer t.Stop()
	for {
		if err := r.Tick(ctx, r.o.Clock.Now()); err != nil && ctx.Err() == nil {
			r.log.Error("maintenance tick failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C():
		}
	}
}

// Tick runs one maintenance round as of now. Every step is idempotent, and
// a failing step does not keep the later ones from running; all errors are
// returned joined.
func (r *Runner) Tick(ctx context.Context, now time.Time) error {
	var errs []error
	errs = append(errs, r.diskGuard())
	errs = append(errs, r.rollup(ctx, now))
	r.firstRollupOnce.Do(func() { close(r.firstRollup) })
	if r.lastRetention.IsZero() || now.Sub(r.lastRetention) >= retentionEvery {
		r.lastRetention = now
		errs = append(errs, r.retention(ctx, now))
	}
	errs = append(errs, r.backup(ctx, now))
	return errors.Join(errs...)
}

func (r *Runner) diskGuard() error {
	if r.o.MinFreeMB <= 0 {
		return nil
	}
	free, err := r.o.FreeBytes(r.o.DataDir)
	if err != nil {
		return fmt.Errorf("maintenance: disk guard: %w", err)
	}
	minMB := uint64(r.o.MinFreeMB)
	resumeMB := minMB + max(minMB/10, resumeMarginMB)
	st := r.o.Store
	switch paused := st.SampleWritesPaused(); {
	case !paused && free < minMB<<20:
		st.SetSampleWritesPaused(true)
		r.log.Warn("low disk space: sample writes paused", "free_mb", free>>20, "min_free_mb", minMB)
	case paused && free >= resumeMB<<20:
		st.SetSampleWritesPaused(false)
		r.log.Info("disk space recovered: sample writes resumed", "free_mb", free>>20)
	}
	return nil
}

func floor(ms, step int64) int64 { return ms - ms%step }

func ceil(ms, step int64) int64 { return floor(ms+step-1, step) }

// notBeforeCutoff moves from up to the first whole bucket of step that the
// retention keep cannot have trimmed as of nowMS. A bucket that straddles
// the cutoff may already have lost source rows; rebuilding it would replace
// a complete aggregate with a partial one.
func notBeforeCutoff(from, nowMS int64, keep time.Duration, step int64) int64 {
	if keep <= 0 {
		return from
	}
	cutoff := nowMS - keep.Milliseconds()
	if cutoff <= 0 {
		return from
	}
	return max(from, ceil(cutoff, step))
}

// progress reads a rollup watermark from the settings table. ok is false
// (and the result is fallback) when no valid watermark is stored.
func (r *Runner) progress(ctx context.Context, key string, fallback int64) (int64, bool, error) {
	return watermark(ctx, r.o.Store, key, fallback)
}

// HourlyRollupMark returns how far the hourly sample rollup (samples_1m ->
// samples_1h) has got: every hour bucket that starts before mark (Unix ms)
// has been aggregated at least once. The runner redoes the last two complete
// hours each time an hour completes (see rollupHours), so a bucket can still
// change until mark has moved two hours past its start. ok is false until
// the runner has recorded a mark. Readers outside this package (the report
// service, decision P5-h) use this instead of the settings key.
func HourlyRollupMark(ctx context.Context, st *store.Store) (mark int64, ok bool, err error) {
	return watermark(ctx, st, keyRollup1h, 0)
}

// watermark reads a rollup watermark from the settings table. ok is false
// (and the result is fallback) when no valid watermark is stored.
func watermark(ctx context.Context, st *store.Store, key string, fallback int64) (int64, bool, error) {
	v, ok, err := st.GetSetting(ctx, key)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		return fallback, false, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback, false, nil
	}
	return n, true, nil
}

// advance rolls up [from, to) in windows of at most step and records the
// watermark after each window.
func (r *Runner) advance(ctx context.Context, key string, from, to, step int64, fn rollupFunc) error {
	for from < to {
		end := min(from+step, to)
		if err := fn(ctx, from, end); err != nil {
			return err
		}
		if err := r.o.Store.SetSetting(ctx, key, strconv.FormatInt(end, 10)); err != nil {
			return err
		}
		from = end
	}
	return nil
}

// rollup runs the three rollups. Each runs even if another failed; the
// hourly sample rollup never goes past the minutes that are aggregated.
func (r *Runner) rollup(ctx context.Context, now time.Time) error {
	nowMS := now.UnixMilli()
	// Retention may have run with a later clock reading than now.
	cutNowMS := max(nowMS, r.lastRetention.UnixMilli())
	first := !r.started
	err := errors.Join(
		r.rollupMinutes(ctx, nowMS, cutNowMS, first),
		r.rollupHours(ctx, nowMS, cutNowMS, first),
		r.rollupProbes(ctx, nowMS, cutNowMS, first),
	)
	if err == nil {
		r.started = true
	}
	return err
}

// rollupMinutes aggregates raw samples up to the start of the running minute.
func (r *Runner) rollupMinutes(ctx context.Context, nowMS, cutNowMS int64, first bool) error {
	to := floor(nowMS, minuteMS)
	from, _, err := r.progress(ctx, keyRollup1m, floor(nowMS-r.o.RetentionRaw.Milliseconds(), minuteMS))
	if err != nil {
		return fmt.Errorf("maintenance: rollup raw -> 1m: %w", err)
	}
	if first {
		// Late samples committed shortly before a crash may not have been
		// re-aggregated; redo everything that could still have been late.
		from = min(from, floor(nowMS-maxLateMS, minuteMS))
	}
	if d, ok := r.o.Store.TakeRawDirtyMin(); ok && (r.dirty == 0 || d < r.dirty) {
		r.dirty = d
	}
	if r.dirty != 0 {
		from = min(from, floor(r.dirty, minuteMS))
	}
	from = notBeforeCutoff(from, cutNowMS, r.o.RetentionRaw, minuteMS)
	if err := r.advance(ctx, keyRollup1m, from, to, rawWindowMS, r.rollRaw); err != nil {
		return fmt.Errorf("maintenance: rollup raw -> 1m: %w", err)
	}
	r.dirty = 0
	return nil
}

// rollupHours aggregates 1-minute samples once a new hour is complete. The
// last two complete hours are always redone to pick up late samples.
func (r *Runner) rollupHours(ctx context.Context, nowMS, cutNowMS int64, first bool) error {
	hto := floor(nowMS, hourMS)
	hwm, _, err := r.progress(ctx, keyRollup1h, floor(nowMS-r.o.RetentionM1.Milliseconds(), hourMS))
	if err != nil {
		return fmt.Errorf("maintenance: rollup 1m -> 1h: %w", err)
	}
	if !first && hto <= hwm {
		return nil
	}
	// An hour whose minutes are not all aggregated would be built from
	// missing data and, once older than two hours, never redone.
	m1, ok, err := r.progress(ctx, keyRollup1m, 0)
	if err != nil {
		return fmt.Errorf("maintenance: rollup 1m -> 1h: %w", err)
	}
	if !ok {
		return nil
	}
	to := min(hto, floor(m1, hourMS))
	from := notBeforeCutoff(min(hwm, hto-2*hourMS), cutNowMS, r.o.RetentionM1, hourMS)
	if err := r.advance(ctx, keyRollup1h, from, to, hourlyWindowMS, r.roll1m); err != nil {
		return fmt.Errorf("maintenance: rollup 1m -> 1h: %w", err)
	}
	return nil
}

// rollupProbes aggregates probe results once a new hour is complete, again
// redoing the last two complete hours.
func (r *Runner) rollupProbes(ctx context.Context, nowMS, cutNowMS int64, first bool) error {
	hto := floor(nowMS, hourMS)
	pwm, _, err := r.progress(ctx, keyRollupProbes, floor(nowMS-r.o.RetentionRaw.Milliseconds(), hourMS))
	if err != nil {
		return fmt.Errorf("maintenance: rollup probe results -> 1h: %w", err)
	}
	if !first && hto <= pwm {
		return nil
	}
	from := notBeforeCutoff(min(pwm, hto-2*hourMS), cutNowMS, r.o.RetentionRaw, hourMS)
	if err := r.advance(ctx, keyRollupProbes, from, hto, hourlyWindowMS, r.rollProbes); err != nil {
		return fmt.Errorf("maintenance: rollup probe results -> 1h: %w", err)
	}
	return nil
}

func (r *Runner) retention(ctx context.Context, now time.Time) error {
	st := r.o.Store
	cutoff := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	var errs []error
	for _, x := range []struct {
		table string
		keep  time.Duration
	}{
		{"samples_raw", r.o.RetentionRaw},
		{"samples_1m", r.o.RetentionM1},
		{"samples_1h", r.o.RetentionH1},
		{"probe_results_raw", r.o.RetentionRaw},
		{"probe_results_1h", r.o.RetentionH1},
	} {
		if x.keep <= 0 {
			continue
		}
		if _, err := st.DeleteSamplesBefore(ctx, x.table, cutoff(x.keep), retentionBatch); err != nil {
			errs = append(errs, fmt.Errorf("maintenance: retention %s: %w", x.table, err))
		}
	}
	if r.o.RetentionAlerts > 0 {
		if _, err := st.DeleteResolvedAlertsBefore(ctx, cutoff(r.o.RetentionAlerts), retentionBatch); err != nil {
			errs = append(errs, fmt.Errorf("maintenance: retention alerts: %w", err))
		}
	}
	if r.o.RetentionAudit > 0 {
		if _, err := st.DeleteAuditBefore(ctx, cutoff(r.o.RetentionAudit), retentionBatch); err != nil {
			errs = append(errs, fmt.Errorf("maintenance: retention audit_log: %w", err))
		}
	}
	if r.o.RetentionClients > 0 {
		if _, err := st.DeleteClientDataBefore(ctx, cutoff(r.o.RetentionClients), retentionBatch); err != nil {
			errs = append(errs, fmt.Errorf("maintenance: retention clients: %w", err))
		}
	}
	return errors.Join(errs...)
}

// backup takes a scheduled snapshot when one is due. It is skipped while the
// disk guard holds (a snapshot needs space too) and, after a failure, until
// backupRetryAt.
func (r *Runner) backup(ctx context.Context, now time.Time) error {
	if r.o.BackupInterval <= 0 || r.o.Store.SampleWritesPaused() || now.Before(r.backupRetryAt) {
		return nil
	}
	if err := r.backupIfDue(ctx, now); err != nil {
		r.backupRetryAt = now.Add(min(backupRetryDelay, r.o.BackupInterval))
		return err
	}
	return nil
}

func (r *Runner) backupIfDue(ctx context.Context, now time.Time) error {
	if r.lastBackup.IsZero() {
		list, err := ListBackups(r.o.BackupDir)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			r.lastBackup = time.UnixMilli(list[0].CreatedAt)
		}
	}
	if !r.lastBackup.IsZero() && now.Sub(r.lastBackup) < r.o.BackupInterval {
		return nil
	}
	info, err := Backup(ctx, r.o.Store, r.o.BackupDir, r.o.BackupKeep, r.o.Clock)
	if info.Name != "" {
		// The snapshot was written even if pruning old ones failed.
		r.lastBackup = now
		r.log.Info("backup written", "name", info.Name, "bytes", info.Size)
	}
	return err
}
