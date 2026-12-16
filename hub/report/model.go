package report

// DocVersion is the version of the Doc layout. Stored documents keep the
// version they were generated with.
const DocVersion = 1

// Doc is one generated report. Its JSON form is what the settings table
// stores under "report:<id>:<period_start>" and what the history API returns.
// Every slice is non-nil so that it encodes as [] rather than null.
type Doc struct {
	Version       int               `json:"version"`
	ReportID      int64             `json:"report_id"`
	Name          string            `json:"name"`
	Period        string            `json:"period"` // "weekly" | "monthly"
	TZ            string            `json:"tz"`
	Locale        string            `json:"locale"`
	ScopeType     string            `json:"scope_type"`
	ScopeValue    string            `json:"scope_value"`
	ScopeName     string            `json:"scope_name"`   // group name, device name, or "" for the global scope
	PeriodStart   int64             `json:"period_start"` // Unix ms, inclusive
	PeriodEnd     int64             `json:"period_end"`   // Unix ms, exclusive
	PrevStart     int64             `json:"prev_start"`   // start of the previous period, which ends at PeriodStart
	GeneratedAt   int64             `json:"generated_at"`
	DeviceCount   int               `json:"device_count"`
	Availability  []AvailabilityRow `json:"availability"`
	Alerts        AlertSummary      `json:"alerts"`
	Resources     []ResourceRow     `json:"resources"`
	DiskForecasts []ForecastRow     `json:"disk_forecasts"`
	Expiring      []ExpiryRow       `json:"expiring"`
	Traffic       []TrafficRow      `json:"traffic"`
}

// AvailabilityRow is one device of the availability ranking (lowest first).
type AvailabilityRow struct {
	DeviceID   int64   `json:"device_id"`
	DeviceName string  `json:"device_name"`
	Percent    float64 `json:"percent"` // floored to two decimals, as on the status pages
}

// AlertSummary counts the alerts fired during the period.
type AlertSummary struct {
	Total      int              `json:"total"`
	Critical   int              `json:"critical"`
	Warning    int              `json:"warning"`
	Info       int              `json:"info"`
	TopDevices []AlertDeviceRow `json:"top_devices"` // at most 5
}

// AlertDeviceRow is the alert count of one device.
type AlertDeviceRow struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	Total      int    `json:"total"`
	Critical   int    `json:"critical"`
	Warning    int    `json:"warning"`
	Info       int    `json:"info"`
}

// Stat is the average and peak of a percentage metric over the period and
// their change against the previous period, in percentage points. Values are
// rounded to two decimals; nil means no data.
type Stat struct {
	Avg        *float64 `json:"avg"`
	Peak       *float64 `json:"peak"`
	AvgChange  *float64 `json:"avg_change"`
	PeakChange *float64 `json:"peak_change"`
}

// ResourceRow holds CPU, memory and disk usage of one device. Disk is the
// fullest mount point: the largest per-mount average and the largest peak.
type ResourceRow struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	CPU        Stat   `json:"cpu"`
	Mem        Stat   `json:"mem"`
	Disk       Stat   `json:"disk"`
}

// ForecastRow is a mount point predicted to reach 100% within 14 days of the
// end of the period.
type ForecastRow struct {
	DeviceID   int64   `json:"device_id"`
	DeviceName string  `json:"device_name"`
	Mount      string  `json:"mount"`
	Days       float64 `json:"days"` // one decimal
}

// ExpiryRow is a TLS certificate or domain that expires within 30 days.
type ExpiryRow struct {
	ProbeID    int64   `json:"probe_id"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`        // "tls" | "domain"
	DeviceID   int64   `json:"device_id"`   // 0 for probes run by the hub
	DeviceName string  `json:"device_name"` // "" for probes run by the hub
	DaysLeft   float64 `json:"days_left"`   // one decimal; negative when already expired
}

// TrafficRow is the traffic used in the current billing cycle of a device
// that has a traffic plan.
type TrafficRow struct {
	DeviceID   int64    `json:"device_id"`
	DeviceName string   `json:"device_name"`
	CycleStart int64    `json:"cycle_start"`
	UsedBytes  int64    `json:"used_bytes"`
	QuotaBytes int64    `json:"quota_bytes"` // 0: no quota
	Percent    *float64 `json:"percent"`     // two decimals; nil without a quota
}
