package api

import "strconv"

// ParseID is the one rule for numeric ids in URL paths: a positive decimal
// integer in canonical form ([1-9][0-9]*) that fits in int64. "+5", "007",
// "5 ", "0x5" and "" are not ids; every route answers them with 404.
func ParseID(s string) (int64, bool) {
	if s == "" || s[0] < '1' || s[0] > '9' {
		return 0, false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(s, 10, 64) // fails only above int64
	return id, err == nil
}
