package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	// SessionCookie is the name of the session cookie.
	SessionCookie = "ovp_session"
	// SessionTTL is how long a session lives; it is renewed once less than half remains.
	SessionTTL = 7 * 24 * time.Hour
	// APITokenPrefix starts every personal API token.
	APITokenPrefix = ingest.PrefixAPI

	totpPendingTTL = 10 * time.Minute
	// recoveryKeyPurpose names the key derived from the master key that
	// recovery-code hashes are keyed with.
	recoveryKeyPurpose = "ovp/totp-recovery-codes/v1"
	tokenTouchEvery    = time.Minute
	recoveryKeyPrefix  = "totp_recovery:"

	// maxLoginNameLen bounds the user name part of the limiter key; longer
	// names are treated as unknown users.
	maxLoginNameLen = 64
	// dummyPassword is hashed once to give unknown-user logins the cost of a real check.
	dummyPassword = "dummy-password-for-timing"
)

var (
	ErrUnauthenticated     = errors.New("auth: not authenticated")
	ErrInvalidCredentials  = errors.New("auth: invalid username or password")
	ErrTOTPRequired        = errors.New("auth: verification code required")
	ErrInvalidTOTP         = errors.New("auth: invalid verification code")
	ErrTOTPAlreadyEnabled  = errors.New("auth: two-step verification is already enabled")
	ErrTOTPNotStarted      = errors.New("auth: two-step verification setup was not started or has expired")
	ErrInvalidTokenRequest = errors.New("auth: invalid API token request")

	// errNoSecretBox is returned by the TOTP methods of a Service built without a secret.Box.
	errNoSecretBox = errors.New("auth: secret box not configured")
)

// LockedError is returned by Login while the IP address or user name is locked out.
type LockedError struct {
	Until time.Time
	// JustLocked is true on the failure that triggered the lockout, so the
	// caller can raise the security notification exactly once.
	JustLocked bool
}

func (e *LockedError) Error() string { return "auth: too many failed logins, locked" }

// Authenticated is the result of authenticating a request.
type Authenticated struct {
	Principal Principal
	User      *store.User
	// SessionID is the cookie value for cookie sessions, empty for API tokens.
	SessionID string
	// RenewedUntil is non-zero when the session was extended and the cookie must be re-sent.
	RenewedUntil time.Time
}

// Service ties the users, sessions and api_tokens tables to the auth primitives.
type Service struct {
	// HashCost is the PBKDF2 iteration count for new password hashes.
	// Tests lower it; production code leaves the default.
	HashCost int
	// Limiter throttles failed logins.
	Limiter *Limiter

	st  *store.Store
	box *secret.Box
	clk clock.Clock

	mu      sync.Mutex
	pending map[int64]pendingTOTP
	// lastStep is the TOTP time step last accepted per user ID, so that a
	// code works only once (RFC 6238 section 5.2): a code whose step is not
	// newer is refused. It lives in memory: a code is valid for about 90 s
	// (one step either side), so after a restart, which takes about that
	// long, the window of a code seen before it has all but closed.
	lastStep map[int64]int64

	dummyOnce sync.Once
	dummyHash string
}

type pendingTOTP struct {
	secret  string
	expires time.Time
}

// NewService returns a Service. box may be nil; then the methods that seal
// or unseal TOTP secrets return an error (the rest work).
func NewService(st *store.Store, box *secret.Box, clk clock.Clock) *Service {
	return &Service{
		HashCost: PasswordIterations,
		Limiter:  NewLimiter(clk),
		st:       st,
		box:      box,
		clk:      clk,
		pending:  map[int64]pendingTOTP{},
		lastStep: map[int64]int64{},
	}
}

// acceptTOTPStep records step as the user's last accepted TOTP step. It
// reports false, recording nothing, when step is not newer than the last
// accepted one: the code was used already, or an older code is replayed.
func (s *Service) acceptTOTPStep(userID, step int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, ok := s.lastStep[userID]; ok && step <= last {
		return false
	}
	s.lastStep[userID] = step
	return true
}

// cost is the iteration count for new hashes; HashCost 0 means production strength.
func (s *Service) cost() int {
	if s.HashCost == 0 {
		return PasswordIterations
	}
	return s.HashCost
}

// HashSessionID returns the value stored in sessions.id_hash for a cookie value.
func HashSessionID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (s *Service) principalOf(u *store.User) Principal {
	return Principal{UserID: u.ID, Username: u.Username, Role: Role(u.Role)}
}

// ---------- sessions ----------

// CreateSession starts a session and returns the cookie value (32 random bytes, base64url).
func (s *Service) CreateSession(ctx context.Context, userID int64, ip, userAgent string) (id string, expires time.Time, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	id = base64.RawURLEncoding.EncodeToString(raw)
	now := s.clk.Now()
	expires = now.Add(SessionTTL)
	if len(userAgent) > 255 {
		userAgent = userAgent[:255]
	}
	err = s.st.CreateSession(ctx, store.Session{
		IDHash: HashSessionID(id), UserID: userID,
		CreatedAt: now.UnixMilli(), ExpiresAt: expires.UnixMilli(), IP: ip, UserAgent: userAgent,
	})
	return id, expires, err
}

// AuthenticateSession resolves a cookie value. It extends the session when
// less than half of SessionTTL remains. Sessions that have expired or belong
// to a disabled user are deleted.
func (s *Service) AuthenticateSession(ctx context.Context, id string) (*Authenticated, error) {
	return s.authSession(ctx, id, true)
}

func (s *Service) authSession(ctx context.Context, id string, renew bool) (*Authenticated, error) {
	if id == "" {
		return nil, ErrUnauthenticated
	}
	hash := HashSessionID(id)
	se, err := s.st.SessionByHash(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.clk.Now()
	if se.ExpiresAt <= now.UnixMilli() {
		_ = s.st.DeleteSession(ctx, hash)
		return nil, ErrUnauthenticated
	}
	u, err := s.st.UserByID(ctx, se.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		_ = s.st.DeleteSession(ctx, hash)
		return nil, ErrUnauthenticated
	}
	a := &Authenticated{Principal: s.principalOf(u), User: u, SessionID: id}
	if renew && time.UnixMilli(se.ExpiresAt).Sub(now) < SessionTTL/2 {
		until := now.Add(SessionTTL)
		if err := s.st.ExtendSession(ctx, hash, until.UnixMilli()); err != nil {
			return nil, err
		}
		a.RenewedUntil = until
	}
	return a, nil
}

// Logout deletes the session behind a cookie value.
func (s *Service) Logout(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	return s.st.DeleteSession(ctx, HashSessionID(id))
}

// ---------- API tokens ----------

// CreateAPIToken issues "ovp_pat_<43 chars>". scope is "read" or "write";
// expiresAt (Unix ms) may be nil for a token that never expires.
func (s *Service) CreateAPIToken(ctx context.Context, userID int64, name, scope string, expiresAt *int64) (plain string, tok *store.APIToken, err error) {
	now := s.clk.Now().UnixMilli()
	if name == "" || len(name) > 64 || (scope != "read" && scope != "write") || (expiresAt != nil && *expiresAt <= now) {
		return "", nil, ErrInvalidTokenRequest
	}
	plain, hash := ingest.NewToken(APITokenPrefix)
	id, err := s.st.CreateAPIToken(ctx, userID, name, hash, scope, expiresAt, now)
	if err != nil {
		return "", nil, err
	}
	return plain, &store.APIToken{ID: id, UserID: userID, Name: name, Scope: scope, ExpiresAt: expiresAt, CreatedAt: now}, nil
}

// AuthenticateToken resolves a personal API token (ovp_pat_) or the token
// of a paired phone (ovp_mob_). Widget tokens (ovp_wgt_) are rejected here:
// only the mobile summary route accepts them, through AuthenticateMobile.
func (s *Service) AuthenticateToken(ctx context.Context, plain string) (*Authenticated, error) {
	if strings.HasPrefix(plain, MobileTokenPrefix) {
		a, _, err := s.AuthenticateMobile(ctx, plain)
		return a, err
	}
	if !strings.HasPrefix(plain, APITokenPrefix) {
		return nil, ErrUnauthenticated
	}
	tok, err := s.st.APITokenByHash(ctx, ingest.HashToken(plain))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.clk.Now()
	if tok.ExpiresAt != nil && *tok.ExpiresAt <= now.UnixMilli() {
		return nil, ErrUnauthenticated
	}
	u, err := s.st.UserByID(ctx, tok.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, ErrUnauthenticated
	}
	if tok.LastUsedAt == nil || now.Sub(time.UnixMilli(*tok.LastUsedAt)) >= tokenTouchEvery {
		_ = s.st.TouchAPIToken(ctx, tok.ID, now.UnixMilli())
	}
	p := s.principalOf(u)
	p.ViaToken = true
	p.ReadOnly = tok.Scope == "read"
	return &Authenticated{Principal: p, User: u}, nil
}

// Authenticate resolves the caller of r: a Bearer API token if an
// Authorization header is present, otherwise the session cookie.
func (s *Service) Authenticate(r *http.Request) (*Authenticated, error) {
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, tok, ok := strings.Cut(h, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			return nil, ErrUnauthenticated
		}
		return s.AuthenticateToken(r.Context(), strings.TrimSpace(tok))
	}
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	return s.AuthenticateSession(r.Context(), c.Value)
}

// Recheck reports whether the credentials of r (API token or session
// cookie, as for Authenticate) still sign in userID: the session or token
// exists and has not expired, and the user is not disabled. Long-lived
// requests such as event streams call it periodically so that logout,
// session revocation and disabling the user end them. Unlike Authenticate
// it never extends the session: the response that would carry the renewed
// cookie has already been sent. It returns ErrUnauthenticated when the
// credentials no longer belong to userID.
func (s *Service) Recheck(r *http.Request, userID int64) error {
	var (
		a   *Authenticated
		err error
	)
	if r.Header.Get("Authorization") != "" {
		a, err = s.Authenticate(r)
	} else {
		c, cerr := r.Cookie(SessionCookie)
		if cerr != nil {
			return ErrUnauthenticated
		}
		a, err = s.authSession(r.Context(), c.Value, false)
	}
	if err != nil {
		return err
	}
	if a.Principal.UserID != userID {
		return ErrUnauthenticated
	}
	return nil
}

// ---------- login ----------

// LoginResult is returned by a successful Login.
type LoginResult struct {
	SessionID string
	Expires   time.Time
	User      *store.User
}

// dummy returns a valid hash at the service's cost, computed once. Unknown
// users are checked against it so that their logins take as long as real ones.
func (s *Service) dummy() string {
	s.dummyOnce.Do(func() {
		h, err := HashPasswordCost(dummyPassword, s.cost())
		if err != nil {
			// An out-of-range HashCost must not leave an empty hash, which
			// VerifyPassword would reject instantly.
			h, _ = HashPasswordCost(dummyPassword, PasswordIterations)
		}
		s.dummyHash = h
	})
	return s.dummyHash
}

// Warm computes the dummy hash used for unknown-user logins, so the first
// such login is not slower than later ones. Call it once HashCost is final
// (the hub calls it after configuring the Service); NewService does not,
// because HashCost may still change after construction.
func (s *Service) Warm() { s.dummy() }

// Login checks the password and, when two-step verification is on, the TOTP
// or recovery code, then starts a session. Errors: *LockedError,
// ErrInvalidCredentials, ErrTOTPRequired, ErrInvalidTOTP.
func (s *Service) Login(ctx context.Context, username, password, code, ip, userAgent string) (*LoginResult, error) {
	u, err := s.CheckLogin(ctx, username, password, code, ip)
	if err != nil {
		return nil, err
	}
	_ = s.st.DeleteExpiredSessions(ctx, s.clk.Now().UnixMilli())
	id, expires, err := s.CreateSession(ctx, u.ID, ip, userAgent)
	if err != nil {
		return nil, err
	}
	return &LoginResult{SessionID: id, Expires: expires, User: u}, nil
}

// CheckLogin is Login without the session: it applies the lockout, checks
// the password and the second factor, resets the user's failure counter on
// success and returns the user. The caller starts the session (the HTTP API
// does so with (*api.Server).StartSession). Errors: *LockedError,
// ErrInvalidCredentials, ErrTOTPRequired, ErrInvalidTOTP.
func (s *Service) CheckLogin(ctx context.Context, username, password, code, ip string) (*store.User, error) {
	keys := loginKeys(username, ip)
	if err := s.lockedErr(ctx, keys); err != nil {
		return nil, err
	}
	return s.verifyLogin(ctx, keys, username, password, code)
}

// loginKeys returns the limiter keys of a login attempt: "ip:<ip>" and
// "user:<lower-cased name, at most maxLoginNameLen bytes>".
func loginKeys(username, ip string) []string {
	name := strings.ToLower(username)
	if len(name) > maxLoginNameLen {
		name = name[:maxLoginNameLen] // never store attacker-sized limiter keys
	}
	return []string{"ip:" + ip, "user:" + name}
}

// lockedErr returns a *LockedError when any of keys is locked, otherwise nil.
// A user key that an administrator unlocked (ClearLockout, possibly in
// another process) after it was locked is reset instead.
func (s *Service) lockedErr(ctx context.Context, keys []string) error {
	for _, k := range keys {
		if until, locked := s.Limiter.Locked(k); locked {
			if s.unlockedSince(ctx, k, until.Add(-LoginLockout)) {
				s.Limiter.Reset(k)
				continue
			}
			return &LockedError{Until: until}
		}
	}
	return nil
}

// unlockKeyPrefix starts the settings key that ClearLockout writes for a
// limiter key: "login_unlock:user:<name>", value the time in Unix ms.
const unlockKeyPrefix = "login_unlock:"

// ClearLockout lifts the sign-in lockout of username (its "user:" limiter
// key) here and in the hub that is serving: the limiter lives in the
// serving process's memory, so the CLI rescue commands, which run in a
// process of their own, leave the time of the rescue in the settings table.
// The serving hub consults it only for a locked user key, and lifts a lock
// that began at or before that time; a later lockout stays.
//
// A record is removed once it has done its work or can no longer do any:
// when it lifts a lock, when a lock that began after it is seen, and when
// the user next signs in successfully.
func (s *Service) ClearLockout(ctx context.Context, username string) error {
	key := loginKeys(username, "")[1]
	s.Limiter.Reset(key)
	return s.st.SetSetting(ctx, unlockKeyPrefix+key, strconv.FormatInt(s.clk.Now().UnixMilli(), 10))
}

// LiftLockout lifts the sign-in lockout of username in this process. The
// serving hub uses it (an administrator's password reset in the panel):
// the limiter is its own, so no record for another process is needed, and
// any record a CLI rescue left is removed.
func (s *Service) LiftLockout(ctx context.Context, username string) {
	key := loginKeys(username, "")[1]
	s.Limiter.Reset(key)
	s.dropUnlockRecord(ctx, key)
}

// unlockedSince reports whether ClearLockout ran for the user key k at or
// after lockedAt. The record is removed either way: one that predates the
// lock can lift no lock now or later. Any error counts as no.
func (s *Service) unlockedSince(ctx context.Context, k string, lockedAt time.Time) bool {
	if !strings.HasPrefix(k, "user:") {
		return false
	}
	raw, ok, err := s.st.GetSetting(ctx, unlockKeyPrefix+k)
	if err != nil || !ok {
		return false
	}
	_ = s.st.DeleteSetting(context.WithoutCancel(ctx), unlockKeyPrefix+k)
	at, err := strconv.ParseInt(raw, 10, 64)
	return err == nil && at >= lockedAt.UnixMilli()
}

// dropUnlockRecord removes the ClearLockout record of the user key k, if
// there is one. It reads first, so a sign-in without a record costs no
// write.
func (s *Service) dropUnlockRecord(ctx context.Context, k string) {
	if _, ok, err := s.st.GetSetting(ctx, unlockKeyPrefix+k); err == nil && ok {
		_ = s.st.DeleteSetting(context.WithoutCancel(ctx), unlockKeyPrefix+k)
	}
}

// fail records a wrong password or code against every key. It returns a
// *LockedError with JustLocked when this failure locked a key, a plain
// *LockedError when a key is locked already (another request locked it while
// this one was hashing), and reason otherwise.
func (s *Service) fail(ctx context.Context, keys []string, reason error) error {
	lockedNow := false
	for _, k := range keys {
		if s.Limiter.Fail(k) {
			lockedNow = true
		}
	}
	if lockedNow {
		return &LockedError{Until: s.clk.Now().Add(LoginLockout), JustLocked: true}
	}
	if err := s.lockedErr(ctx, keys); err != nil {
		return err
	}
	return reason
}

// verifyLogin is CheckLogin after the initial lockout check. Password hashing
// takes long enough for concurrent attempts to lock a key meanwhile, so every
// answer that would reveal something about the password re-checks the lock:
// once a key is locked, in-flight attempts get *LockedError, never a verdict.
func (s *Service) verifyLogin(ctx context.Context, keys []string, username, password, code string) (*store.User, error) {
	fail := func(reason error) error { return s.fail(ctx, keys, reason) }

	var u *store.User
	err := store.ErrNotFound // over-long names are treated as unknown users
	if len(username) <= maxLoginNameLen {
		u, err = s.st.UserByName(ctx, username)
	}
	if errors.Is(err, store.ErrNotFound) {
		VerifyPassword(s.dummy(), password) // keep timing independent of whether the user exists
		return nil, fail(ErrInvalidCredentials)
	}
	if err != nil {
		return nil, err
	}
	if !VerifyPassword(u.PasswordHash, password) || u.Disabled {
		return nil, fail(ErrInvalidCredentials)
	}
	// The password is right. Re-check before saying anything that confirms
	// it (ErrTOTPRequired, success) and before a recovery code is consumed.
	if err := s.lockedErr(ctx, keys); err != nil {
		return nil, err
	}
	if u.TOTPSecretEnc != nil {
		if code == "" {
			return nil, ErrTOTPRequired
		}
		ok, err := s.checkSecondFactor(ctx, u, code)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fail(ErrInvalidTOTP)
		}
		if err := s.lockedErr(ctx, keys); err != nil {
			return nil, err
		}
	}
	s.Limiter.Reset(keys[1])
	// Any lock a CLI rescue record could still lift would begin after now,
	// so the record has no work left.
	s.dropUnlockRecord(ctx, keys[1])
	return u, nil
}

func (s *Service) checkSecondFactor(ctx context.Context, u *store.User, code string) (bool, error) {
	if s.box == nil {
		return false, errNoSecretBox
	}
	code = strings.TrimSpace(code)
	secretRaw, err := s.box.Unseal(u.TOTPSecretEnc)
	if err != nil {
		return false, fmt.Errorf("auth: unseal TOTP secret: %w", err)
	}
	if step, ok := matchTOTP(string(secretRaw), code, s.clk.Now()); ok {
		// A valid code of a step that is not newer than the last accepted
		// one is a replay; it is never a recovery code either.
		return s.acceptTOTPStep(u.ID, step), nil
	}
	return s.consumeRecoveryCode(ctx, u.ID, code)
}

// recoveryKey is the HMAC key of recovery-code hashes, derived from the
// master key (s.box must be set).
//
// If the master key changes, HMAC'd recovery codes can no longer be
// verified. That matches the rest of the hub's secrets under the same key:
// the sealed TOTP secret itself (checkSecondFactor then fails before any
// recovery code is tried) and the sealed notification channel configs. The
// rescue is the same as for a lost authenticator: "ovp-hub user
// disable-totp <name>", which needs no master key.
func (s *Service) recoveryKey() []byte { return s.box.DeriveKey(recoveryKeyPurpose) }

// consumeRecoveryCode removes the matching hash from settings in one write
// transaction, so a recovery code works exactly once. Hashes are HMAC'd
// (hmacRecoveryCode); bare SHA-256 hashes written by pre-release hubs are
// still accepted (recoveryCodeMatches).
func (s *Service) consumeRecoveryCode(ctx context.Context, userID int64, code string) (bool, error) {
	if s.box == nil {
		return false, errNoSecretBox
	}
	hkey := s.recoveryKey()
	key := recoveryKeyPrefix + strconv.FormatInt(userID, 10)
	used := false
	err := s.st.Write(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var hashes []string
		if err := json.Unmarshal([]byte(raw), &hashes); err != nil {
			return nil
		}
		rest := hashes[:0]
		for _, h := range hashes {
			if !used && recoveryCodeMatches(hkey, h, code) {
				used = true
				continue
			}
			rest = append(rest, h)
		}
		if !used {
			return nil
		}
		out, _ := json.Marshal(rest)
		_, err = tx.ExecContext(ctx, `UPDATE settings SET value = ? WHERE key = ?`, string(out), key)
		return err
	})
	return used && err == nil, err
}

// ---------- passwords ----------

// ChangePassword verifies the current password, stores the new one, clears
// must_change_password and ends every other session of the user. Re-entering
// the current password is a guess like a sign-in, so it shares the login
// lockout of ip and the user's name: a wrong current password counts as a
// failure, and while either key is locked nothing is checked or changed.
// The counters are never reset here. Errors: *LockedError,
// ErrInvalidCredentials, ErrPasswordTooShort, ErrPasswordTooLong.
func (s *Service) ChangePassword(ctx context.Context, userID int64, current, next, keepSessionID, ip string) error {
	u, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	keys := loginKeys(u.Username, ip)
	if err := s.lockedErr(ctx, keys); err != nil {
		return err
	}
	return s.changePassword(ctx, u, keys, current, next, keepSessionID)
}

// changePassword is ChangePassword after the initial lockout check. Like
// verifyLogin it re-checks the lock after hashing, so a request that was
// already in flight when concurrent failures locked a key gets *LockedError
// and commits nothing.
func (s *Service) changePassword(ctx context.Context, u *store.User, keys []string, current, next, keepSessionID string) error {
	if !VerifyPassword(u.PasswordHash, current) {
		return s.fail(ctx, keys, ErrInvalidCredentials)
	}
	// The password is right. Re-check before a policy error on next could
	// confirm that to a request that is already locked out.
	if err := s.lockedErr(ctx, keys); err != nil {
		return err
	}
	if err := ValidatePassword(next); err != nil {
		return err
	}
	hash, err := HashPasswordCost(next, s.cost())
	if err != nil {
		return err
	}
	return s.commitPassword(ctx, u.ID, keys, hash, keepSessionID)
}

// commitPassword stores the new hash and ends the user's other sessions,
// unless a key was locked while the new password was being hashed: then it
// returns *LockedError and changes nothing.
func (s *Service) commitPassword(ctx context.Context, userID int64, keys []string, hash, keepSessionID string) error {
	if err := s.lockedErr(ctx, keys); err != nil {
		return err
	}
	if err := s.st.SetUserPassword(ctx, userID, hash, false); err != nil {
		return err
	}
	keep := ""
	if keepSessionID != "" {
		keep = HashSessionID(keepSessionID)
	}
	return s.st.DeleteUserSessions(ctx, userID, keep)
}

// SetPassword overwrites a password without knowing the old one (admin or
// command-line reset) and ends all sessions of the user.
func (s *Service) SetPassword(ctx context.Context, userID int64, next string, mustChange bool) error {
	if err := ValidatePassword(next); err != nil {
		return err
	}
	hash, err := HashPasswordCost(next, s.cost())
	if err != nil {
		return err
	}
	if err := s.st.SetUserPassword(ctx, userID, hash, mustChange); err != nil {
		return err
	}
	return s.st.DeleteUserSessions(ctx, userID, "")
}

// Hash hashes a password with the service's cost after checking the length policy.
func (s *Service) Hash(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	return HashPasswordCost(password, s.cost())
}

// ---------- TOTP enrolment ----------

// BeginTOTP generates a secret and keeps it in memory for 10 minutes until ConfirmTOTP.
func (s *Service) BeginTOTP(ctx context.Context, userID int64) (secretB32, uri string, err error) {
	if s.box == nil {
		return "", "", errNoSecretBox // ConfirmTOTP could never seal the secret
	}
	u, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if u.TOTPSecretEnc != nil {
		return "", "", ErrTOTPAlreadyEnabled
	}
	secretB32, err = NewTOTPSecret()
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	s.pending[userID] = pendingTOTP{secret: secretB32, expires: s.clk.Now().Add(totpPendingTTL)}
	s.mu.Unlock()
	return secretB32, TOTPURI(secretB32, meta.Name, u.Username), nil
}

// ConfirmTOTP checks a code against the pending secret, enables two-step
// verification and returns the recovery codes (shown to the user once).
func (s *Service) ConfirmTOTP(ctx context.Context, userID int64, code string) ([]string, error) {
	if s.box == nil {
		return nil, errNoSecretBox
	}
	s.mu.Lock()
	p, ok := s.pending[userID]
	s.mu.Unlock()
	now := s.clk.Now()
	if !ok || !now.Before(p.expires) {
		return nil, ErrTOTPNotStarted
	}
	step, ok := matchTOTP(p.secret, strings.TrimSpace(code), now)
	if !ok {
		return nil, ErrInvalidTOTP
	}
	sealed, err := s.box.Seal([]byte(p.secret))
	if err != nil {
		return nil, err
	}
	plain, hashes, err := NewRecoveryCodes(s.recoveryKey())
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(hashes)
	if err := s.st.SetSetting(ctx, recoveryKeyPrefix+strconv.FormatInt(userID, 10), string(raw)); err != nil {
		return nil, err
	}
	if err := s.st.SetUserTOTP(ctx, userID, sealed); err != nil {
		return nil, err
	}
	s.mu.Lock()
	delete(s.pending, userID)
	// The code that confirmed the new secret is used up: it cannot sign in.
	s.lastStep[userID] = step
	s.mu.Unlock()
	return plain, nil
}

// DisableTOTP turns two-step verification off and discards the recovery codes.
func (s *Service) DisableTOTP(ctx context.Context, userID int64) error {
	if err := s.st.SetUserTOTP(ctx, userID, nil); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.lastStep, userID) // a later enrolment starts with a new secret
	s.mu.Unlock()
	return s.st.DeleteSetting(ctx, recoveryKeyPrefix+strconv.FormatInt(userID, 10))
}
