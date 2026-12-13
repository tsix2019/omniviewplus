package mobile

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newTestPairing() (*pairing, *clock.Fake) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	return newPairing(clk), clk
}

// mustStart opens a code for the user and fails the test if that fails.
func mustStart(t *testing.T, p *pairing, userID int64) (code, key string) {
	t.Helper()
	code, key, _, err := p.start(userID)
	if err != nil {
		t.Fatalf("start(%d): %v", userID, err)
	}
	return code, key
}

func TestPairCodeIsEightDigitsAndOneTime(t *testing.T) {
	p, clk := newTestPairing()
	code, _, exp, err := p.start(7)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9]{8}$`).MatchString(code) {
		t.Fatalf("code = %q", code)
	}
	if !exp.Equal(clk.Now().Add(5 * time.Minute)) {
		t.Fatalf("expires = %v", exp)
	}
	if uid, err := p.complete(code, nil); err != nil || uid != 7 {
		t.Fatalf("complete = %d, %v", uid, err)
	}
	if _, err := p.complete(code, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("second use err = %v; want errPairCode", err)
	}
}

func TestPairStartReplacesTheUsersPreviousCode(t *testing.T) {
	p, _ := newTestPairing()
	first, firstKey := mustStart(t, p, 7)
	other, _ := mustStart(t, p, 8)
	second, _ := mustStart(t, p, 7)
	if _, err := p.complete(first, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("replaced code still works: %v", err)
	}
	if _, err := p.completeQR(first, firstKey, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("replaced QR key still works: %v", err)
	}
	if uid, err := p.complete(second, nil); err != nil || uid != 7 {
		t.Fatalf("new code = %d, %v", uid, err)
	}
	if uid, err := p.complete(other, nil); err != nil || uid != 8 {
		t.Fatalf("another user's code was touched: %d, %v", uid, err)
	}
}

func TestPairCodeExpires(t *testing.T) {
	p, clk := newTestPairing()
	early, _ := mustStart(t, p, 1)
	clk.Advance(5*time.Minute - time.Millisecond)
	if _, err := p.complete(early, nil); err != nil {
		t.Fatalf("code refused just before expiry: %v", err)
	}
	late, _ := mustStart(t, p, 1)
	clk.Advance(5 * time.Minute)
	if _, err := p.complete(late, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("expired code err = %v; want errPairCode", err)
	}
}

// TestFiveFailuresVoidManualEntryOfEveryOpenCode: a failed manual entry
// counts against every open code, and five of them end manual entry of a
// code (its QR key still works: TestScanPairingIgnoresFailedGuesses).
func TestFiveFailuresVoidManualEntryOfEveryOpenCode(t *testing.T) {
	p, _ := newTestPairing()
	code, _ := mustStart(t, p, 1)
	wrong := "00000000"
	if wrong == code {
		wrong = "11111111"
	}
	for i := 0; i < pairMaxFailures-1; i++ {
		if _, err := p.complete(wrong, nil); !errors.Is(err, errPairCode) {
			t.Fatalf("wrong code accepted: %v", err)
		}
	}
	survivor, _ := mustStart(t, p, 2) // opened after four failures: it has a clean record
	if _, err := p.complete("", nil); !errors.Is(err, errPairCode) {
		t.Fatal("an empty code was accepted")
	}
	if _, err := p.complete(code, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("code survived %d failures: %v", pairMaxFailures, err)
	}
	if uid, err := p.complete(survivor, nil); err != nil || uid != 2 {
		t.Fatalf("younger code = %d, %v", uid, err)
	}
}

func TestOpenCodesAreBounded(t *testing.T) {
	p, _ := newTestPairing()
	for i := 0; i < pairMaxOpen; i++ {
		if _, _, _, err := p.start(int64(i + 1)); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
	}
	if _, _, _, err := p.start(pairMaxOpen + 1); !errors.Is(err, errTooManyCodes) {
		t.Fatalf("err = %v; want errTooManyCodes", err)
	}
	if _, _, _, err := p.start(1); err != nil { // replacing an own code is still fine
		t.Fatalf("replacing: %v", err)
	}
}

func TestNormalizeCode(t *testing.T) {
	for in, want := range map[string]string{
		"12345678":   "12345678",
		"1234 5678":  "12345678",
		" 1234-5678": "12345678",
		"1234567":    "",
		"123456789":  "",
		"1234abcd":   "",
		"":           "",
	} {
		if got := normalizeCode(in); got != want {
			t.Errorf("normalizeCode(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestWindowLimiter(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	l := newWindowLimiter(clk, 10, time.Minute)
	for i := 0; i < 10; i++ {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("hit %d refused", i+1)
		}
		clk.Advance(time.Second)
	}
	ok, retry := l.allow("a")
	if ok || retry != 50*time.Second {
		t.Fatalf("11th hit = %v, retry %v; want refused, 50s", ok, retry)
	}
	if ok, _ := l.allow("b"); !ok {
		t.Fatal("another key was limited")
	}
	clk.Advance(50 * time.Second) // the first hit leaves the window
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("still refused after the oldest hit left the window")
	}
	if ok, _ := l.allow("a"); ok {
		t.Fatal("a refused hit must not free a slot")
	}
}

// TestWindowLimiterKeysIPv6ByPrefix: the pairing limiter is keyed on client
// addresses with the D20 rule (preflight B4): one IPv6 /64 is one client.
func TestWindowLimiterKeysIPv6ByPrefix(t *testing.T) {
	l := newWindowLimiter(clock.NewFake(time.UnixMilli(1_790_000_000_000)), 2, time.Minute)
	l.allow("2001:db8:1:2::1")
	l.allow("2001:db8:1:2::2")
	if ok, _ := l.allow("2001:db8:1:2:ffff::3"); ok {
		t.Fatal("a rotated address inside the same /64 escaped the limit")
	}
	if ok, _ := l.allow("2001:db8:1:3::1"); !ok {
		t.Fatal("the neighbouring /64 was limited")
	}
}

// TestPairKeyIs128BitsAndOnlyItsHashIsKept: the QR key (P4-e) is 16 random
// bytes in unpadded base64url, distinct per code, and the table keeps only
// its SHA-256.
func TestPairKeyIs128BitsAndOnlyItsHashIsKept(t *testing.T) {
	p, _ := newTestPairing()
	code, key := mustStart(t, p, 1)
	_, other := mustStart(t, p, 2)
	// The pattern of MobilePairCompleteRequest.key in proto/openapi.yaml.
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`).MatchString(key) {
		t.Fatalf("key %q does not match the OpenAPI pattern", key)
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(key)
	if err != nil || len(raw) != 16 {
		t.Fatalf("key %q decodes to %d bytes, %v; want 16", key, len(raw), err)
	}
	if key == other {
		t.Fatal("two codes share a QR key")
	}
	e := p.codes[code]
	if e == nil {
		t.Fatal("code not in the table")
	}
	if want := sha256.Sum256([]byte(key)); e.keyHash != want {
		t.Fatalf("stored key hash = %x; want sha256(key) %x", e.keyHash, want)
	}
	// No field may hold the key, as text or as its 16 raw bytes.
	v := reflect.ValueOf(*e)
	for i := 0; i < v.NumField(); i++ {
		if b := fieldBytes(v.Field(i)); bytes.Contains(b, []byte(key)) || bytes.Contains(b, raw) {
			t.Fatalf("field %s holds the plain key", v.Type().Field(i).Name)
		}
	}
}

// fieldBytes returns the contents of a string, byte slice or byte array
// field (exported or not), and nil for any other kind.
func fieldBytes(f reflect.Value) []byte {
	switch {
	case f.Kind() == reflect.String:
		return []byte(f.String())
	case (f.Kind() == reflect.Slice || f.Kind() == reflect.Array) && f.Type().Elem().Kind() == reflect.Uint8:
		b := make([]byte, f.Len())
		for j := range b {
			b[j] = byte(f.Index(j).Uint())
		}
		return b
	}
	return nil
}

// TestScanPairingIgnoresFailedGuesses: P4-e. Wrong manual entries void the
// 8-digit code for manual entry only; the QR key still pairs until the code
// expires, and then the code is gone for both paths.
func TestScanPairingIgnoresFailedGuesses(t *testing.T) {
	p, _ := newTestPairing()
	code, key := mustStart(t, p, 1)
	wrong := "00000000"
	if wrong == code {
		wrong = "11111111"
	}
	for i := 0; i < 2*pairMaxFailures; i++ {
		if _, err := p.complete(wrong, nil); !errors.Is(err, errPairCode) {
			t.Fatalf("wrong code accepted: %v", err)
		}
	}
	if _, err := p.complete(code, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("manual entry survived %d failures: %v", 2*pairMaxFailures, err)
	}
	if uid, err := p.completeQR(code, key, nil); err != nil || uid != 1 {
		t.Fatalf("scan after failed guesses = %d, %v; want 1, nil", uid, err)
	}
	if _, err := p.completeQR(code, key, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("second scan err = %v; want errPairCode", err)
	}
	if _, err := p.complete(code, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("code still works by hand after the scan: %v", err)
	}
}

// TestScanPairingNeedsTheRightKey: a wrong key never pairs, does not consume
// the code and does not count as a failed guess against any code.
func TestScanPairingNeedsTheRightKey(t *testing.T) {
	p, _ := newTestPairing()
	code, key := mustStart(t, p, 1)
	otherCode, otherKey := mustStart(t, p, 2)
	bad := []struct{ code, key string }{
		{code, ""},
		{code, otherKey},                       // another code's key
		{otherCode, key},                       // this key with another code
		{code, key[:len(key)-1]},               // truncated
		{code, key + "A"},                      // too long
		{code, strings.ToUpper(key)},           // case matters
		{"", key},                              // no code
		{"00000000", key},                      // unknown code
		{code, string(make([]byte, len(key)))}, // zero bytes
	}
	for i := 0; i < pairMaxFailures; i++ {
		for _, b := range bad {
			if b.code == code && b.key == key {
				continue // strings.ToUpper left a key without lower-case letters unchanged
			}
			if uid, err := p.completeQR(b.code, b.key, nil); !errors.Is(err, errPairCode) {
				t.Fatalf("completeQR(%q, %q) = %d, %v; want errPairCode", b.code, b.key, uid, err)
			}
		}
	}
	// Neither code was consumed or voided for manual entry.
	if uid, err := p.complete(otherCode, nil); err != nil || uid != 2 {
		t.Fatalf("manual entry after wrong keys = %d, %v; want 2, nil", uid, err)
	}
	if uid, err := p.completeQR(code, key, nil); err != nil || uid != 1 {
		t.Fatalf("right key after wrong ones = %d, %v; want 1, nil", uid, err)
	}
}

// TestScanKeyExpiresAndIsSingleUseWithTheCode: the key lives exactly as long
// as its code, and using either one ends both.
func TestScanKeyExpiresAndIsSingleUseWithTheCode(t *testing.T) {
	p, clk := newTestPairing()

	code, key := mustStart(t, p, 1)
	if _, err := p.complete(code, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := p.completeQR(code, key, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("key works after the code was entered by hand: %v", err)
	}

	code, key = mustStart(t, p, 1)
	clk.Advance(pairCodeTTL - time.Millisecond)
	if uid, err := p.completeQR(code, key, nil); err != nil || uid != 1 {
		t.Fatalf("scan just before expiry = %d, %v", uid, err)
	}

	code, key = mustStart(t, p, 1)
	clk.Advance(pairCodeTTL)
	if _, err := p.completeQR(code, key, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("expired key err = %v; want errPairCode", err)
	}
	if n := len(p.codes); n != 0 {
		t.Fatalf("expired code still held: %d entries", n)
	}
}

// TestPairingConcurrent: run with -race. Many clients race to use the same
// code; exactly one of them wins, and other users' codes are untouched.
func TestPairingConcurrent(t *testing.T) {
	p, _ := newTestPairing()
	const users, racers = 20, 16
	codes := make([]string, users)
	keys := make([]string, users)
	for i := range codes {
		codes[i], keys[i] = mustStart(t, p, int64(i+1))
	}
	wins := make([]int, users)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for u := 0; u < users; u++ {
		for r := 0; r < racers; r++ {
			wg.Add(1)
			go func(u, r int) {
				defer wg.Done()
				var uid int64
				var err error
				if r%2 == 0 {
					uid, err = p.completeQR(codes[u], keys[u], nil)
				} else {
					uid, err = p.complete(codes[u], nil)
				}
				if err == nil {
					if uid != int64(u+1) {
						t.Errorf("code of user %d paired user %d", u+1, uid)
					}
					mu.Lock()
					wins[u]++
					mu.Unlock()
				}
			}(u, r)
		}
		wg.Add(1)
		go func() { // starts for fresh users run alongside
			defer wg.Done()
			if _, _, _, err := p.start(int64(1000 + u)); err != nil {
				t.Errorf("start: %v", err)
			}
		}()
	}
	wg.Wait()
	for u, n := range wins {
		if n != 1 {
			t.Errorf("code of user %d was used %d times; want exactly once", u+1, n)
		}
	}
}

// A failed account check leaves the code open: neither consumed nor charged
// with a failure, so the user can fix the account and use the same code.
func TestPairCheckFailureKeepsTheCode(t *testing.T) {
	p := newPairing(clock.NewFake(time.UnixMilli(1_790_000_000_000)))
	code, key, _, err := p.start(1)
	if err != nil {
		t.Fatal(err)
	}
	refuse := errors.New("account not ready")
	var seen int64
	check := func(uid int64) error { seen = uid; return refuse }
	for i := 0; i < pairMaxFailures+1; i++ {
		if _, err := p.complete(code, check); !errors.Is(err, refuse) || seen != 1 {
			t.Fatalf("manual entry %d: err = %v, user %d; want the check's error for user 1", i, err, seen)
		}
		if _, err := p.completeQR(code, key, check); !errors.Is(err, refuse) {
			t.Fatalf("scan %d: err = %v; want the check's error", i, err)
		}
	}
	if uid, err := p.complete(code, func(int64) error { return nil }); err != nil || uid != 1 {
		t.Fatalf("after the account was fixed: %d, %v", uid, err)
	}
	if _, err := p.completeQR(code, key, nil); !errors.Is(err, errPairCode) {
		t.Fatalf("the code was not consumed: %v", err)
	}
	// A wrong code never reaches the check.
	called := false
	if _, err := p.complete(otherCode(code), func(int64) error { called = true; return nil }); !errors.Is(err, errPairCode) || called {
		t.Fatalf("wrong code: err = %v, check called %v", err, called)
	}
}
