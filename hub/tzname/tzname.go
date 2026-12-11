// Package tzname checks and loads the IANA time zone names the hub stores
// (recurring silences, traffic plans). It keeps a small cache, because zone
// lookups happen in hot paths: every silence in every alert evaluation, every
// report of a device with a monthly traffic plan.
package tzname

import (
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the hub may run in a container without a zoneinfo database
)

// maxLen is the longest zone name the hub accepts; the longest real one is
// about 30 bytes.
const maxLen = 64

// Valid reports whether name may be stored as a time zone: a canonical IANA
// name (see syntax) of at most 64 bytes that loads, and not "Local", which
// would follow the hub's own zone setting and could change under the stored
// value.
func Valid(name string) bool {
	if len(name) > maxLen || name == "Local" || !syntax(name) {
		return false
	}
	_, err := Load(name)
	return err == nil
}

// syntax reports whether name looks like a canonical IANA zone name:
// segments separated by "/", none empty, "." or "..", each made of letters,
// digits, "_", "+" and "-". A zoneinfo directory would also load path
// variants such as "Asia//Shanghai" or "./Asia/Shanghai"; stored, they would
// not load on a hub that has only the embedded database, and each variant
// would take its own place in the zone cache.
func syntax(name string) bool {
	for seg := range strings.SplitSeq(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		for _, c := range []byte(seg) {
			ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '+' || c == '-'
			if !ok {
				return false
			}
		}
	}
	return true
}

// maxLocations caps the zone cache. The API stores canonical zone names
// only (Valid), so a few hundred cover the zone database; past the cap
// zones still load, uncached. A variable so that tests can lower it.
var maxLocations = 512

// locations caches the zones Load has loaded, by name, up to maxLocations
// entries. Only names that load are stored.
var (
	locationsMu sync.RWMutex
	locations   = map[string]*time.Location{}
)

// Load is time.LoadLocation with a cache: loading a zone parses the zone
// database each time.
func Load(name string) (*time.Location, error) {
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
