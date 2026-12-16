package clients

import (
	"strings"
	"testing"
)

func TestMaskMAC(t *testing.T) {
	if got := maskMAC("a4:83:e7:12:34:56"); got != "a4:83:e7:**:**:**" {
		t.Errorf("maskMAC = %q", got)
	}
	if got := maskMAC("weird"); strings.Contains(got, "weird") {
		t.Errorf("maskMAC(weird) = %q", got)
	}
}

func TestMaskedKeyIsStableAndKeyed(t *testing.T) {
	k1 := []byte("0123456789abcdef0123456789abcdef")
	k2 := []byte("fedcba9876543210fedcba9876543210")
	a := maskedKey(k1, 1, "a4:83:e7:12:34:56")
	if a != maskedKey(k1, 1, "a4:83:e7:12:34:56") || !strings.HasPrefix(a, "m-") || len(a) != 18 {
		t.Errorf("maskedKey = %q", a)
	}
	if a == maskedKey(k2, 1, "a4:83:e7:12:34:56") || a == maskedKey(k1, 2, "a4:83:e7:12:34:56") || a == maskedKey(k1, 1, "a4:83:e7:12:34:57") {
		t.Error("maskedKey must depend on the key, the device and the MAC")
	}
}

func TestCanonicalMAC(t *testing.T) {
	if !canonicalMAC("a4:83:e7:12:34:56") {
		t.Error("a lower-case MAC is canonical")
	}
	for _, s := range []string{"", "A4:83:E7:12:34:56", "a4-83-e7-12-34-56", "a4:83:e7:12:34", "a4:83:e7:12:34:5g",
		"a4:83:e7:12:34:56:", "<b>x</b>", "a4:83:e7:12:34:56\u202e"} {
		if canonicalMAC(s) {
			t.Errorf("canonicalMAC(%q) = true", s)
		}
	}
}
