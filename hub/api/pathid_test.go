package api

import "testing"

func TestParseID(t *testing.T) {
	good := map[string]int64{
		"1":                   1,
		"42":                  42,
		"9223372036854775807": 9223372036854775807,
	}
	for s, want := range good {
		if got, ok := ParseID(s); !ok || got != want {
			t.Errorf("ParseID(%q) = %d, %v; want %d, true", s, got, ok, want)
		}
	}
	bad := []string{
		"0", "+5", "007", "-1", "5 ", " 5", "0x5", "1e3", "5.0",
		"9223372036854775808", "99999999999999999999", "", "５", "1_000",
	}
	for _, s := range bad {
		if got, ok := ParseID(s); ok {
			t.Errorf("ParseID(%q) = %d, true; want false", s, got)
		}
	}
}
