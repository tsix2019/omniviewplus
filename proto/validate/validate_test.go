package validate

import (
	"regexp"
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	if MaxFrameBytes != 1048576 {
		t.Errorf("MaxFrameBytes = %d, want 1048576", MaxFrameBytes)
	}
	if MaxSamples != 4000 {
		t.Errorf("MaxSamples = %d, want 4000", MaxSamples)
	}
	if MaxProbeResults != 500 {
		t.Errorf("MaxProbeResults = %d, want 500", MaxProbeResults)
	}
}

func TestCleanString(t *testing.T) {
	tests := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{"empty", "", 10, ""},
		{"unchanged", "web-01", 255, "web-01"},
		{"exact length", "abcde", 5, "abcde"},
		{"truncated", "abcdef", 5, "abcde"},
		{"newline and tab removed", "a\nb\tc\r", 10, "abc"},
		{"nul and escape removed", "a\x00b\x1bc", 10, "abc"},
		{"delete removed", "a\x7fb", 10, "ab"},
		{"c1 control removed", "a\u0085b\u009fc", 10, "abc"},
		{"space kept", "ubuntu 24.04", 128, "ubuntu 24.04"},
		{"multibyte kept", "服务器-01", 10, "服务器-01"},
		{"truncation counts characters", "服务器监控", 3, "服务器"},
		{"invalid utf8 removed", "a\xffb\xc3", 10, "ab"},
		{"replacement character kept", "a�b", 10, "a�b"},
		{"controls do not count", "\n\n\nabc", 3, "abc"},
		{"zero max", "abc", 0, ""},
		{"negative max", "abc", -1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CleanString(tt.in, tt.max); got != tt.want {
				t.Errorf("CleanString(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
			}
		})
	}
}

func TestMetricName(t *testing.T) {
	pattern := regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	tests := []struct {
		in   string
		want bool
	}{
		{"cpu.usage", true},
		{"diskio.read_bps", true},
		{"load.15", true},
		{"a", true},
		{"a" + strings.Repeat("9", 63), true},
		{"a" + strings.Repeat("9", 64), false},
		{"", false},
		{"Cpu.usage", false},
		{"cpu.Usage", false},
		{"1cpu", false},
		{"_cpu", false},
		{".cpu", false},
		{"cpu usage", false},
		{"cpu-usage", false},
		{"cpu/usage", false},
		{"cpu.usage\n", false},
		{"cpu.使用率", false},
	}
	for _, tt := range tests {
		if got := MetricName(tt.in); got != tt.want {
			t.Errorf("MetricName(%q) = %v, want %v", tt.in, got, tt.want)
		}
		if got := pattern.MatchString(tt.in); got != tt.want {
			t.Errorf("test table disagrees with the spec pattern for %q", tt.in)
		}
	}
}

func TestUpgradeLimits(t *testing.T) {
	if MaxUpgradeSums != 64<<10 || MaxUpgradeSig != 128 {
		t.Errorf("MaxUpgradeSums, MaxUpgradeSig = %d, %d; want 65536, 128", MaxUpgradeSums, MaxUpgradeSig)
	}
	// Version, URL, sha256, size and framing take far less than 4 KiB, so an
	// Upgrade with both lists at their limits stays well inside one frame.
	if MaxUpgradeSums+MaxUpgradeSig+4<<10 > MaxFrameBytes/8 {
		t.Errorf("an Upgrade at the limits (%d bytes) is too close to MaxFrameBytes", MaxUpgradeSums+MaxUpgradeSig+4<<10)
	}
}

func TestIsBidiControl(t *testing.T) {
	for _, r := range []rune{'\u202a', '\u202b', '\u202c', '\u202d', '\u202e', '\u2066', '\u2067', '\u2068', '\u2069'} {
		if !IsBidiControl(r) {
			t.Errorf("IsBidiControl(%U) = false", r)
		}
	}
	for _, r := range []rune{'a', ' ', '\u2029', '\u2065', '\u206a', '\u200e', '\u200f'} {
		if IsBidiControl(r) {
			t.Errorf("IsBidiControl(%U) = true", r)
		}
	}
}
