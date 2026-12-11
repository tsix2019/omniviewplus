package traffic

import (
	"context"
	"log/slog"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// DeriveInterval returns how often derived metrics are written: once a minute,
// or once per report interval when that is shorter. The alert engine treats a
// series as "no data" after 3 report intervals without an update, so derived
// series must never be refreshed more slowly than the agents report.
func DeriveInterval(report time.Duration) time.Duration {
	if report > 0 && report < time.Minute {
		return report
	}
	return time.Minute
}

// WriteDerived writes traffic.used / traffic.quota_pct / traffic.days_left once
// for every device whose plan has a quota or an expiry date. The samples go
// through the normal sample path, so they can be charted and alerted on.
func (l *Ledger) WriteDerived(ctx context.Context) error {
	l.mu.Lock()
	err := l.reloadLocked(ctx) // also drops plans of deleted devices (ON DELETE CASCADE)
	plans := make([]store.TrafficPlan, 0, len(l.plans))
	for _, p := range l.plans {
		plans = append(plans, p)
	}
	l.mu.Unlock()
	if err != nil {
		return err
	}

	now := l.clk.Now().UnixMilli()
	var points []store.SamplePoint
	for i := range plans {
		p := &plans[i]
		if p.QuotaBytes <= 0 && p.ExpiresAt == nil {
			continue
		}
		latest, err := l.st.LatestTrafficUsage(ctx, p.DeviceID)
		if err != nil {
			return err
		}
		s := buildStatus(p, latest, now)
		points = append(points, store.SamplePoint{DeviceID: p.DeviceID, Metric: metrics.TrafficUsed, TS: now, Value: float64(s.Used)})
		if s.QuotaPct != nil {
			points = append(points, store.SamplePoint{DeviceID: p.DeviceID, Metric: metrics.TrafficQuotaPct, TS: now, Value: *s.QuotaPct})
		}
		if s.DaysLeft != nil {
			points = append(points, store.SamplePoint{DeviceID: p.DeviceID, Metric: metrics.TrafficDaysLeft, TS: now, Value: *s.DaysLeft})
		}
	}
	if len(points) > 0 {
		l.st.AppendSamples(points)
	}
	return nil
}

// Run calls WriteDerived on every tick until ctx is cancelled.
func (l *Ledger) Run(ctx context.Context, interval time.Duration) {
	t := l.clk.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			if err := l.WriteDerived(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("traffic: write derived metrics failed", "err", err)
			}
		}
	}
}
