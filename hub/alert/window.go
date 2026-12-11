package alert

import (
	"strconv"
	"sync"
	"time"
	_ "time/tzdata" // the hub may run in a container without a zoneinfo database

	"github.com/tsix2019/omniviewplus/hub/store"
)

const minutesPerDay = 24 * 60

// SilenceActive reports whether sl is in effect at now. It looks at time
// only; SilenceMatches answers the scope question.
func SilenceActive(sl *store.Silence, now time.Time) bool {
	nowMS := now.UnixMilli()
	if sl.Recur == "" {
		return nowMS >= sl.StartsAt && nowMS < sl.EndsAt
	}
	if nowMS < sl.StartsAt || (sl.EndsAt != 0 && nowMS >= sl.EndsAt) {
		return false
	}
	if sl.DurationMin <= 0 {
		return false
	}
	tz := sl.TZ
	if tz == "" {
		tz = "UTC"
	}
	loc, err := loadLocation(tz)
	if err != nil {
		return false
	}
	local := now.In(loc)
	minute := local.Hour()*60 + local.Minute()
	end := sl.StartMinute + sl.DurationMin

	// The window that started today.
	if minute >= sl.StartMinute && minute < end && windowDay(sl, local.Weekday()) {
		return true
	}
	// The window that started yesterday and runs past midnight. Yesterday's
	// weekday is derived from today's, not from local.AddDate(0, 0, -1): in a
	// zone whose DST change happens at midnight, "yesterday at this time" may
	// not exist and would normalise to the day before.
	yesterday := (local.Weekday() + 6) % 7
	if end > minutesPerDay && minute < end-minutesPerDay && windowDay(sl, yesterday) {
		return true
	}
	return false
}

// maxLocations caps the zone cache. The API stores canonical zone names
// only (checkWindow), so a few hundred cover the zone database; past the cap
// zones still load, uncached. A variable so that tests can lower it.
var maxLocations = 512

// locations caches the zones loadLocation has loaded, by name, up to
// maxLocations entries. Only names that load are stored.
var (
	locationsMu sync.RWMutex
	locations   = map[string]*time.Location{}
)

// loadLocation is time.LoadLocation with a cache: SilenceActive runs for
// every silence and probe in every evaluation cycle, and loading a zone
// parses the zone database each time.
func loadLocation(name string) (*time.Location, error) {
	locationsMu.RLock()
	loc, ok := locations[name]
	locationsMu.RUnlock()
	if ok {
		return loc, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	locationsMu.Lock()
	if len(locations) < maxLocations {
		locations[name] = loc
	}
	locationsMu.Unlock()
	return loc, nil
}

// windowDay reports whether a window starts on the given day.
func windowDay(sl *store.Silence, day time.Weekday) bool {
	switch sl.Recur {
	case "daily":
		return true
	case "weekly":
		bit := (int(day) + 6) % 7 // time.Monday -> bit 0 ... time.Sunday -> bit 6
		return sl.Weekdays&(1<<bit) != 0
	}
	return false
}

// SilenceMatches reports whether the scope of sl covers the device and/or
// probe. dev is nil (or has ID 0) for a hub-run probe; probeID is 0 when the
// question is about the device itself (metric and offline rules).
func SilenceMatches(sl *store.Silence, dev *store.Device, probeID int64) bool {
	switch sl.ScopeType {
	case "global":
		return true
	case "group":
		return dev != nil && dev.Group != "" && sl.ScopeValue == dev.Group
	case "device":
		return dev != nil && dev.ID != 0 && sl.ScopeValue == strconv.FormatInt(dev.ID, 10)
	case "probe":
		return probeID != 0 && sl.ScopeValue == strconv.FormatInt(probeID, 10)
	}
	return false
}
