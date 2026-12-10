package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestNewTokenFormatAndHash(t *testing.T) {
	seen := map[string]bool{}
	for _, prefix := range []string{PrefixDevice, PrefixEnroll, PrefixAPI} {
		plain, hash := NewToken(prefix)
		if !strings.HasPrefix(plain, prefix) || len(plain) != len(prefix)+43 {
			t.Fatalf("token %q has the wrong shape", plain)
		}
		if !validToken(plain, prefix) {
			t.Fatalf("validToken rejects a fresh token %q", plain)
		}
		sum := sha256.Sum256([]byte(plain))
		if hash != hex.EncodeToString(sum[:]) || hash != HashToken(plain) || len(hash) != 64 {
			t.Fatalf("hash mismatch for %q", plain)
		}
		if seen[plain] {
			t.Fatal("tokens must be unique")
		}
		seen[plain] = true
	}
}

func TestValidTokenAndFingerprint(t *testing.T) {
	plain, _ := NewToken(PrefixDevice)
	bad := []string{
		"", "ovp_dev_", plain[:len(plain)-1], plain + "A",
		strings.Replace(plain, PrefixDevice, PrefixEnroll, 1),
		PrefixDevice + strings.Repeat("!", 43),
	}
	for _, s := range bad {
		if validToken(s, PrefixDevice) {
			t.Errorf("validToken(%q) = true", s)
		}
	}
	fp := strings.Repeat("0123456789abcdef", 4)
	if !validFingerprint(fp) {
		t.Error("valid fingerprint rejected")
	}
	for _, s := range []string{"", fp[:63], fp + "0", strings.ToUpper(fp), strings.Repeat("g", 64)} {
		if validFingerprint(s) {
			t.Errorf("validFingerprint(%q) = true", s)
		}
	}
}
