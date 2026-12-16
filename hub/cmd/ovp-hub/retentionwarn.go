package main

import (
	"fmt"
	"time"

	"github.com/tsix2019/omniviewplus/hub/config"
)

// anomalyH1Advised is the shortest retention.h1 that keeps anomaly rules
// judged (decision P5-r): a baseline reads the hourly samples of the same
// hour 1 to 4 weeks (+1 h) back and needs baseline.MinSamples of them, so
// more than two weeks + 1 h of hourly data. The configuration still allows
// down to 48h (retention.m1's minimum) for small devices; the hub warns.
const anomalyH1Advised = 15 * 24 * time.Hour

// retentionStartupWarning returns the startup warning of decision P5-r, or
// "": with retention.h1 below 15 days anomaly rules may lack the history to
// be judged (a baseline needs about 337h; 15 days leaves a margin), and a
// report's change against the previous period needs that period's hourly
// data. Nothing is refused: the setting is valid, only limiting.
func retentionStartupWarning(cfg *config.Config) string {
	if cfg.Retention.H1 >= anomalyH1Advised {
		return ""
	}
	return fmt.Sprintf("retention.h1 is %s, less than 15 days (360h): anomaly rules need more than 2 weeks + 1h of "+
		"hourly data and are not judged meanwhile, and a report's comparison with the previous period needs one whole "+
		"period of hourly data (a week, or a month for monthly reports) before the reported one", cfg.Retention.H1)
}
