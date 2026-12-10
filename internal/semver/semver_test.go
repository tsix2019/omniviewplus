package semver

import "testing"

func TestValid(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"0.1.0", true},
		{"v0.1.0", true},
		{"1.2.3", true},
		{"10.20.30", true},
		{"1.0.0-alpha", true},
		{"1.0.0-alpha.1", true},
		{"1.0.0-0.3.7", true},
		{"1.0.0-x.7.z.92", true},
		{"1.0.0-rc.1+build.5", true},
		{"1.0.0+20270115", true},
		{"1.0.0+001", true},
		{"99999999999999999999999.0.0", true},
		{"", false},
		{"v", false},
		{"dev", false},
		{"1", false},
		{"1.2", false},
		{"1.2.3.4", false},
		{"01.2.3", false},
		{"1.02.3", false},
		{"1.2.03", false},
		{"1.2.x", false},
		{"1.2.-3", false},
		{"1.2.3-", false},
		{"1.2.3-a..b", false},
		{"1.2.3-01", false},
		{"1.2.3-a_b", false},
		{"1.2.3+", false},
		{"1.2.3+a..b", false},
		{"vv1.2.3", false},
		{"V1.2.3", false},
		{" 1.2.3", false},
		{"1.2.3 ", false},
	}
	for _, tt := range tests {
		if got := Valid(tt.in); got != tt.want {
			t.Errorf("Valid(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestCompare(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"1.0.0", "v1.0.0", 0},
		{"1.0.0+build.1", "1.0.0+build.2", 0},
		{"1.0.0-rc.1+a", "1.0.0-rc.1+b", 0},
		{"0.1.0", "0.1.1", -1},
		{"0.1.1", "0.1.0", 1},
		{"0.9.9", "0.10.0", -1},
		{"0.2.0", "0.10.0", -1},
		{"1.9.9", "2.0.0", -1},
		{"2.0.0", "1.99.99", 1},
		{"v0.1.1", "v0.1.0", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.1-rc.1", "1.0.0", 1},
		{"99999999999999999999998.0.0", "99999999999999999999999.0.0", -1},
		{"dev", "0.1.0", -1},
		{"0.1.0", "dev", 1},
		{"dev", "none", 0},
		{"", "", 0},
	}
	for _, tt := range tests {
		if got := Compare(tt.a, tt.b); got != tt.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

// The ordering example from section 11 of the SemVer 2.0.0 specification.
func TestComparePrereleaseOrder(t *testing.T) {
	ordered := []string{
		"1.0.0-alpha",
		"1.0.0-alpha.1",
		"1.0.0-alpha.beta",
		"1.0.0-beta",
		"1.0.0-beta.2",
		"1.0.0-beta.11",
		"1.0.0-rc.1",
		"1.0.0",
	}
	for i := range ordered {
		for j := range ordered {
			want := 0
			switch {
			case i < j:
				want = -1
			case i > j:
				want = 1
			}
			if got := Compare(ordered[i], ordered[j]); got != want {
				t.Errorf("Compare(%q, %q) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
}
