package alert

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const installLocaleKey = store.InstallLocaleKey // "en" | "zh-CN", written once
const seedLocalizedKey = "seed.localized"       // locale the seeds were renamed to

// localizeErrLogEvery limits how often a failing maybeLocalize is logged.
const localizeErrLogEvery = 10 * time.Minute

// seedNames maps every English seed name (defaults.go and seed_v*.go) to its
// zh-CN name. A test keeps it complete.
var seedNames = map[string]string{
	"Device offline":                  "设备离线",
	"High CPU usage":                  "CPU 使用率过高",
	"High memory usage":               "内存使用率过高",
	"Disk almost full":                "磁盘空间不足",
	"Probe failed":                    "探测失败",
	"Traffic quota above 80%":         "流量用量超过 80%",
	"Traffic quota above 95%":         "流量用量超过 95%",
	"Service expires within 7 days":   "服务将在 7 天内到期",
	"Disk SMART health failed":        "磁盘 SMART 健康检查未通过",
	"Storage pool degraded":           "存储池降级",
	"Failed system services":          "系统服务失败",
	"Temperature high":                "温度过高",
	"WAN down":                        "WAN 断开",
	"WAN packet loss high":            "WAN 丢包率过高",
	"Container crashed":               "容器异常退出",
	"Container restarting repeatedly": "容器频繁重启",
	"Container unhealthy":             "容器健康检查失败",
}

// SeedName returns the name of an English seed in loc.
func SeedName(english, loc string) string {
	if loc == "zh-CN" {
		if n, ok := seedNames[english]; ok {
			return n
		}
	}
	return english
}

// normLocale maps a stored language to one the seeds have names in: "" and
// unknown values mean "en".
func normLocale(loc string) string {
	if loc == "zh-CN" {
		return loc
	}
	return "en"
}

// installLocale returns install.locale, fixing it from the first admin's
// locale the first time users exist ("" and unknown values mean "en").
// ok is false while no user exists yet.
func installLocale(ctx context.Context, st *store.Store) (loc string, ok bool, err error) {
	if v, ok, err := st.GetSetting(ctx, installLocaleKey); err != nil || ok {
		return normLocale(v), ok, err
	}
	admin, ok, err := st.FirstAdminLocale(ctx)
	if err != nil || !ok {
		return "", false, err
	}
	loc = normLocale(admin)
	err = st.Write(ctx, func(tx *sql.Tx) error {
		// Whoever writes first wins; the value never changes afterwards.
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING`,
			installLocaleKey, loc); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, installLocaleKey).Scan(&loc)
	})
	if err != nil {
		return "", false, err
	}
	return normLocale(loc), true, nil
}

// seedDef is a seed rule's identity: what localizeSeeds compares to tell an
// untouched seed from one the user changed.
type seedDef struct {
	name, kind, metric, label, op string
	threshold                     float64
}

func seedDefs() []seedDef {
	var out []seedDef
	for _, r := range defaultRules(0) {
		out = append(out, seedDef{r.Name, r.Kind, r.Metric, r.Label, r.Op, r.Threshold})
	}
	for _, r := range seedRulesV2() {
		out = append(out, seedDef{r.name, "metric", r.metric, "*", r.op, r.threshold})
	}
	for _, r := range seedRulesV3() {
		out = append(out, seedDef{r.name, "metric", r.metric, "*", r.op, r.threshold})
	}
	for _, r := range seedRulesV4() {
		out = append(out, seedDef{r.name, "metric", r.metric, "*", r.op, r.threshold})
	}
	return out
}

// localizeSeeds renames, once per database, every global rule that still
// equals a seed definition exactly (name, kind, metric, label, op, threshold)
// to its name in loc. It writes seedLocalizedKey in the same transaction and,
// once that commits, logs how many rules it renamed.
func localizeSeeds(ctx context.Context, st *store.Store, loc string) error {
	renamed, ran := int64(0), false
	err := st.Write(ctx, func(tx *sql.Tx) error {
		renamed, ran = 0, false
		var done string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, seedLocalizedKey).Scan(&done)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		for _, d := range seedDefs() {
			name := SeedName(d.name, loc)
			if name == d.name {
				continue
			}
			res, err := tx.ExecContext(ctx, `UPDATE alert_rules SET name = ?
				WHERE scope_type = 'global' AND name = ? AND kind = ? AND metric = ? AND label = ? AND op = ? AND threshold = ?`,
				name, d.name, d.kind, d.metric, d.label, d.op, d.threshold)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			renamed += n
		}
		ran = true
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`, seedLocalizedKey, loc)
		return err
	})
	if err == nil && ran {
		slog.Info("alert: named the default rules in the install language", "locale", loc, "renamed", renamed)
	}
	return err
}

// maybeLocalize names the default rules in the language chosen at setup
// (D39), once: it waits for the first user, then renames the untouched seeds.
// Only the goroutine that runs tick calls it. Failures are retried on the
// next cycle and logged at most once per localizeErrLogEvery.
func (e *Engine) maybeLocalize(ctx context.Context) {
	if e.localized {
		return
	}
	err := e.localize(ctx)
	if err == nil || ctx.Err() != nil {
		return
	}
	now := e.clk.Now()
	if e.localizeErrLog.IsZero() || now.Sub(e.localizeErrLog) >= localizeErrLogEvery {
		e.localizeErrLog = now
		slog.Warn("alert: naming the default rules in the install language failed, will retry", "err", err)
	}
}

func (e *Engine) localize(ctx context.Context) error {
	loc, ok, err := installLocale(ctx, e.st)
	if err != nil || !ok {
		return err // no user yet: the next cycle asks again
	}
	if _, done, err := e.st.GetSetting(ctx, seedLocalizedKey); err != nil || done {
		e.localized = done
		return err
	}
	if err := localizeSeeds(ctx, e.st, loc); err != nil {
		return err
	}
	e.localized = true
	return nil
}
