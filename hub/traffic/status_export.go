package traffic

import "github.com/tsix2019/omniviewplus/hub/store"

// StatusAt is the status GET /api/v1/devices/{id}/traffic shows for plan p
// at nowMS, given the device's latest usage row (nil when none was recorded):
// the cycle containing nowMS, with zero counters when latest belongs to an
// earlier cycle. It is exported so that the periodic reports (hub/report)
// show exactly the panel's current-cycle numbers.
func StatusAt(p *store.TrafficPlan, latest *store.TrafficUsage, nowMS int64) *Status {
	return buildStatus(p, latest, nowMS)
}
