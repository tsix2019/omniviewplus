package semver

import (
	"encoding/json"
	"os"
	"testing"
)

// vectors.json is shared with the mobile app (mobile/src/update/semver.ts),
// so both implementations are held to the same cases.
type vectorFile struct {
	Valid []struct {
		In   string `json:"in"`
		Want bool   `json:"want"`
	} `json:"valid"`
	Compare []struct {
		A    string `json:"a"`
		B    string `json:"b"`
		Want int    `json:"want"`
	} `json:"compare"`
	// Ordered is the SemVer 2.0.0 section 11 example, lowest first.
	Ordered []string `json:"ordered"`
}

func loadVectors(t *testing.T) vectorFile {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectorFile
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Valid) == 0 || len(v.Compare) == 0 || len(v.Ordered) == 0 {
		t.Fatal("vectors.json has an empty table")
	}
	return v
}

func TestSharedVectors(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.Valid {
		if got := Valid(c.In); got != c.Want {
			t.Errorf("Valid(%q) = %v, want %v", c.In, got, c.Want)
		}
	}
	for _, c := range v.Compare {
		if got := Compare(c.A, c.B); got != c.Want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.A, c.B, got, c.Want)
		}
	}
	for i := range v.Ordered {
		for j := range v.Ordered {
			want := 0
			switch {
			case i < j:
				want = -1
			case i > j:
				want = 1
			}
			if got := Compare(v.Ordered[i], v.Ordered[j]); got != want {
				t.Errorf("Compare(%q, %q) = %d, want %d", v.Ordered[i], v.Ordered[j], got, want)
			}
		}
	}
}
