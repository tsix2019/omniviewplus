package tzname

import (
	"strings"
	"testing"
	"time"
)

func TestValid(t *testing.T) {
	for _, name := range []string{"UTC", "Asia/Shanghai", "Etc/GMT+5", "America/Argentina/Buenos_Aires"} {
		if !Valid(name) {
			t.Errorf("Valid(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"", "Local", "Mars/Olympus", "Asia//Shanghai", "Asia/./Shanghai", "./Asia/Shanghai",
		"/etc/x", "Asia/Shanghai/", "Asia/../Asia/Shanghai", "Asia/Shang hai", `Asia\Shanghai`,
		"Etc/" + strings.Repeat("A", 61)} {
		if Valid(name) {
			t.Errorf("Valid(%q) = true, want false", name)
		}
	}
}

// A cached time zone gives the same answer as a fresh load, and a bad name
// is not cached.
func TestLoadCache(t *testing.T) {
	for range 2 {
		loc, err := Load("Asia/Shanghai")
		if err != nil || loc.String() != "Asia/Shanghai" {
			t.Fatalf("Load = %v, %v", loc, err)
		}
	}
	if _, err := Load("Mars/Olympus"); err == nil {
		t.Fatal("an unknown zone loaded")
	}
	locationsMu.RLock()
	_, ok := locations["Mars/Olympus"]
	locationsMu.RUnlock()
	if ok {
		t.Fatal("an unknown zone was cached")
	}
}

// The zone cache stops growing at its cap; zones past it still load.
func TestLoadCacheIsCapped(t *testing.T) {
	locationsMu.Lock()
	saved, savedMax := locations, maxLocations
	locations, maxLocations = map[string]*time.Location{}, 2
	locationsMu.Unlock()
	t.Cleanup(func() {
		locationsMu.Lock()
		locations, maxLocations = saved, savedMax
		locationsMu.Unlock()
	})

	for _, name := range []string{"Asia/Shanghai", "Europe/Berlin", "America/New_York", "Asia/Tokyo"} {
		if loc, err := Load(name); err != nil || loc.String() != name {
			t.Fatalf("Load(%q) = %v, %v", name, loc, err)
		}
	}
	locationsMu.RLock()
	n := len(locations)
	locationsMu.RUnlock()
	if n != 2 {
		t.Fatalf("%d cached zones, want the cap of 2", n)
	}
}
