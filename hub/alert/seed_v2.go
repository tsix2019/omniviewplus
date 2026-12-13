package alert

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// seedRulesV2Key marks that the v0.3 default rules were offered to this database.
// Later seed sets must use a new key (seed.rules.v3, ...) and never reuse this one.
const seedRulesV2Key = "seed.rules.v2"

type seedRule struct {
	name        string
	metric      string
	op          string
	threshold   float64
	recoverAt   *float64 // nil = same as threshold
	durationSec int
	severity    string
}

func seedRulesV2() []seedRule {
	tempRecover := 80.0
	return []seedRule{
		{"Traffic quota above 80%", metrics.TrafficQuotaPct, ">", 80, nil, 0, "warning"},
		{"Traffic quota above 95%", metrics.TrafficQuotaPct, ">", 95, nil, 0, "critical"},
		{"Service expires within 7 days", metrics.TrafficDaysLeft, "<", 7, nil, 0, "warning"},
		{"Disk SMART health failed", metrics.SmartHealth, "<", 1, nil, 0, "critical"},
		{"Storage pool degraded", metrics.PoolHealth, ">", 0, nil, 0, "critical"},
		{"Failed system services", metrics.SvcFailed, ">", 0, nil, 300, "warning"},
		{"Temperature high", metrics.TempCelsius, ">", 85, &tempRecover, 300, "warning"},
	}
}

// SeedRulesV2 inserts the v0.3 default global rules exactly once per database.
// Once the marker is written, rules the user edits or deletes are never restored.
// A metric that already has a global rule (created by the user before the
// upgrade) is skipped, so no duplicate thresholds appear. Once install.locale
// is set the rules are named in that language (D39); before it, they are
// written in English and maybeLocalize renames them later.
func SeedRulesV2(ctx context.Context, st *store.Store, clk clock.Clock) error {
	return seedOnce(ctx, st, clk, seedRulesV2Key, seedRulesV2())
}

// seedOnce inserts rules as global metric rules unless the settings already
// hold key, and then records key, all in one transaction: a failure leaves
// nothing behind and the next pass tries again. A metric that already has a
// global metric rule is skipped. Names follow install.locale (D39).
func seedOnce(ctx context.Context, st *store.Store, clk clock.Clock, key string, rules []seedRule) error {
	now := clk.Now().UnixMilli()
	return st.Write(ctx, func(tx *sql.Tx) error {
		var marker string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&marker)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		covered := map[string]bool{}
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT metric FROM alert_rules WHERE scope_type = 'global' AND kind = 'metric'`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m string
			if err := rows.Scan(&m); err != nil {
				rows.Close()
				return err
			}
			covered[m] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		var loc string // "" (not set yet) names them in English
		if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, installLocaleKey).Scan(&loc); err != nil &&
			!errors.Is(err, sql.ErrNoRows) {
			return err
		}

		for _, r := range rules {
			if covered[r.metric] {
				continue
			}
			var recoverAt any
			if r.recoverAt != nil {
				recoverAt = *r.recoverAt
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO alert_rules
				(name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
				 duration_sec, severity, repeat_sec, channel_ids, enabled, created_at)
				VALUES (?, 'global', '', 'metric', ?, '*', ?, ?, ?, ?, ?, 1800, '[]', 1, ?)`,
				SeedName(r.name, loc), r.metric, r.op, r.threshold, recoverAt, r.durationSec, r.severity, now); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`,
			key, strconv.FormatInt(now, 10))
		return err
	})
}
