package mobile

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ratelimit"
)

const (
	pairCodeTTL     = 5 * time.Minute
	pairMaxFailures = 5
	pairMaxOpen     = 1000
	pairCodeDigits  = 8
	// pairKeyBytes is the size of the random key the QR code carries next
	// to the code (P4-e): 128 bits, sent as unpadded base64url (22
	// characters) in the k parameter of ovp://pair?u=…&c=…&k=….
	pairKeyBytes = 16
)

var (
	errPairCode     = errors.New("mobile: invalid pairing code")
	errTooManyCodes = errors.New("mobile: too many open pairing codes")
)

type pairEntry struct {
	userID  int64
	expires time.Time
	// keyHash is the SHA-256 of the QR key; the key itself is not kept.
	keyHash [sha256.Size]byte
	// failures counts the failed manual entries made while this code was
	// open. At pairMaxFailures the code no longer works by hand, but its QR
	// key still does until the code expires (P4-e).
	failures int
}

// pairing holds the open pairing codes. They live in memory only: a restart
// voids them, which costs the user one more click.
//
// Each code can be used in two ways, and either one consumes it:
//   - by hand, with the 8 digits alone (complete). A failed manual entry
//     cannot tell which code it was aimed at, so it counts against every
//     open code, and a code with pairMaxFailures failures no longer works
//     by hand: no code can be guessed at more than five times.
//   - by scanning the QR code, with the digits and the 128-bit key
//     (completeQR). Failed manual entries do not affect this path, so an
//     anonymous client typing wrong codes cannot stop a scan from working
//     (P4-e). A wrong key counts against nothing: it cannot be guessed.
type pairing struct {
	clk   clock.Clock
	mu    sync.Mutex
	codes map[string]*pairEntry
}

func newPairing(clk clock.Clock) *pairing {
	return &pairing{clk: clk, codes: map[string]*pairEntry{}}
}

// start issues a fresh code and QR key for the user and voids the user's
// previous code. The key is returned once and only its hash is kept.
func (p *pairing) start(userID int64) (code, key string, expires time.Time, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clk.Now()
	p.sweep(now)
	for c, e := range p.codes {
		if e.userID == userID {
			delete(p.codes, c)
		}
	}
	if len(p.codes) >= pairMaxOpen {
		return "", "", time.Time{}, errTooManyCodes
	}
	raw := make([]byte, pairKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", time.Time{}, err
	}
	key = base64.RawURLEncoding.EncodeToString(raw)
	for {
		code, err = randomDigits(pairCodeDigits)
		if err != nil {
			return "", "", time.Time{}, err
		}
		if _, taken := p.codes[code]; taken {
			continue
		}
		e := &pairEntry{userID: userID, expires: now.Add(pairCodeTTL), keyHash: sha256.Sum256([]byte(key))}
		p.codes[code] = e
		return code, key, e.expires, nil
	}
}

// complete consumes a code entered by hand and returns its user. Pass the
// code through normalizeCode first. A miss counts as one failed attempt
// against every open code; see pairing.
//
// check, when not nil, runs for a matching code before it is consumed (the
// account checks). When it fails, complete returns its error and the code
// stays open, uncharged: the user can fix the account and use it again.
func (p *pairing) complete(code string, check func(userID int64) error) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep(p.clk.Now())
	if e, ok := p.codes[code]; ok && code != "" && e.failures < pairMaxFailures {
		if check != nil {
			if err := check(e.userID); err != nil {
				return 0, err
			}
		}
		delete(p.codes, code)
		return e.userID, nil
	}
	for _, e := range p.codes {
		if e.failures < pairMaxFailures {
			e.failures++
		}
	}
	return 0, errPairCode
}

// completeQR consumes a code scanned from the QR code, given with its key,
// and returns its user. Pass the code through normalizeCode first. The key
// is compared in constant time, and a miss of any kind gives the same error
// after the same work, so the reply does not tell whether the code exists.
// Failed manual entries do not affect this path, and a miss here does not
// count against any code. check works as for complete.
func (p *pairing) completeQR(code, key string, check func(userID int64) error) (int64, error) {
	got := sha256.Sum256([]byte(key))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep(p.clk.Now())
	var want [sha256.Size]byte // all zeros: no key hashes to it
	e, ok := p.codes[code]
	if ok {
		want = e.keyHash
	}
	match := subtle.ConstantTimeCompare(got[:], want[:]) == 1
	if !ok || !match || code == "" || key == "" {
		return 0, errPairCode
	}
	if check != nil {
		if err := check(e.userID); err != nil {
			return 0, err
		}
	}
	delete(p.codes, code)
	return e.userID, nil
}

func (p *pairing) sweep(now time.Time) {
	for c, e := range p.codes {
		if !now.Before(e.expires) {
			delete(p.codes, c)
		}
	}
}

// normalizeCode drops spaces and dashes; anything but 8 digits becomes "".
func normalizeCode(s string) string {
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	if len(s) != pairCodeDigits {
		return ""
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return s
}

func randomDigits(n int) (string, error) {
	b := make([]byte, n)
	for i := range b {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		b[i] = byte('0' + v.Int64())
	}
	return string(b), nil
}

// windowLimiter limits pairing attempts per client address. It is the
// shared sliding-window limiter (internal/ratelimit, preflight B4), so it
// follows D20: IPv6 per /64, at most ratelimit.MaxKeys clients, new clients
// let through untracked while the table is full, and no per-request scans.
// Failing open is safe here: the guess resistance of pairing comes from the
// per-code cap of pairMaxFailures and from the 128-bit QR key, not from
// this limiter, which only keeps one client from hogging the endpoint.
type windowLimiter struct {
	w *ratelimit.Window
}

func newWindowLimiter(clk clock.Clock, limit int, window time.Duration) *windowLimiter {
	return &windowLimiter{w: ratelimit.NewWindow(clk, limit, window)}
}

// allow records a hit for key (a client address, as api.ClientIP gives it).
// When the key already has limit hits in the window it refuses (without
// recording) and says when the oldest one leaves.
func (l *windowLimiter) allow(key string) (bool, time.Duration) {
	return l.w.Allow(key)
}
