package sim

import "testing"

func TestHostNameUsesNamesThenTheDefault(t *testing.T) {
	o := Options{Names: []string{"db-01", "", "nas-01"}}
	for idx, want := range []string{"db-01", "sim-0001", "nas-01", "sim-0003"} {
		if got := o.hostName(idx); got != want {
			t.Errorf("hostName(%d) = %q, want %q", idx, got, want)
		}
	}
}

func TestNormalizeDefaultsThePlatform(t *testing.T) {
	o := Options{URL: "ws://x/ws/agent", Agents: 1, EnrollToken: "t"}
	if err := o.normalize(); err != nil {
		t.Fatal(err)
	}
	if o.Platform != "simulator" {
		t.Errorf("Platform = %q, want simulator", o.Platform)
	}
}

func TestClampFraction(t *testing.T) {
	for _, c := range []struct{ v, want float64 }{{-1, 0.1}, {0.5, 0.5}, {2, 0.95}} {
		if got := clampFraction(c.v, 0.1, 0.95); got != c.want {
			t.Errorf("clampFraction(%v) = %v, want %v", c.v, got, c.want)
		}
	}
}
