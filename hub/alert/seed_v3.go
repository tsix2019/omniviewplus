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

// seedRulesV3Key marks that the router default rules (phase 3 spec 2.3) were
// offered to this database. Later seed sets must use a new key.
const seedRulesV3Key = "seed.rules.v3"

func seedRulesV3() []seedRule {
	return []seedRule{
		// 60 s: a PPPoE redial does not alert.
		{"WAN down", metrics.WANUp, "<", 1, nil, 60, "critical"},
		{"WAN packet loss high", metrics.WANLossPct, ">", 20, nil, 120, "warning"},
	}
}

// SeedRulesV3 inserts the router default global rules exactly once per
// database. Rules the user edits or deletes afterwards are never restored, and
// a metric that already has a global metric rule is skipped. Names follow
// install.locale as in SeedRulesV2 (D39).
func SeedRulesV3(ctx context.Context, st *store.Store, clk clock.Clock) error {
	now := clk.Now().UnixMilli()
	return st.Write(ctx, func(tx *sql.Tx) error {
		var marker string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, seedRulesV3Key).Scan(&marker)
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

		var loc string
		if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, installLocaleKey).Scan(&loc); err != nil &&
			!errors.Is(err, sql.ErrNoRows) {
			return err
		}

		for _, r := range seedRulesV3() {
			if covered[r.metric] {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO alert_rules
				(name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
				 duration_sec, severity, repeat_sec, channel_ids, enabled, created_at)
				VALUES (?, 'global', '', 'metric', ?, '*', ?, ?, NULL, ?, ?, 1800, '[]', 1, ?)`,
				SeedName(r.name, loc), r.metric, r.op, r.threshold, r.durationSec, r.severity, now); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`,
			seedRulesV3Key, strconv.FormatInt(now, 10))
		return err
	})
}
