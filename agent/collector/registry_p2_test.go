package collector

import "testing"

var deepNames = []string{"sensors", "gpu", "smart", "pools", "containers", "services"}

func registered(spec string) map[string]Collector {
	out := map[string]Collector{}
	for _, c := range Enabled(spec) {
		out[c.Name()] = c
	}
	return out
}

func TestDeepCollectorsRegistered(t *testing.T) {
	all := registered("all")
	for _, name := range deepNames {
		if all[name] == nil {
			t.Errorf("collector %q is not registered on this platform/build", name)
		}
	}
}

func TestDeepCollectorsCanBeDisabled(t *testing.T) {
	some := registered("all,-smart,-containers")
	if some["smart"] != nil || some["containers"] != nil {
		t.Error("-smart,-containers did not disable the collectors")
	}
	if some["gpu"] == nil {
		t.Error("gpu must stay enabled")
	}
}
