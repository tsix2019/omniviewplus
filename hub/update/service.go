package update

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/semver"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	KeyLatest    = "update.latest"     // version without "v"
	KeyCheckedAt = "update.checked_at" // decimal Unix milliseconds
	KeyNotesURL  = "update.notes_url"

	FirstCheckDelay = 5 * time.Minute
	CheckInterval   = 24 * time.Hour

	// ManualCheckCooldown is the minimum time between two manual CheckNow
	// calls that reach GitHub; calls inside it get the cached result.
	ManualCheckCooldown = 60 * time.Second
)

var ErrDisabled = errors.New("update: checks are disabled")

// Settings is implemented by *store.Store.
type Settings interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Devices is implemented by *store.Store.
type Devices interface {
	GetDevice(ctx context.Context, id int64) (*store.Device, error)
	DeviceCapabilities(ctx context.Context, id int64) ([]string, error)
}

// Agents is implemented by *ingest.Hub.
type Agents interface {
	Online(deviceID int64) bool
	SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool
	OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult))
}

type Options struct {
	Settings  Settings
	Devices   Devices
	Agents    Agents
	Clock     clock.Clock
	GitHub    *ghrelease.Client
	Repo      *Repo
	Enabled   bool         // config key update.check / OVP_UPDATE_CHECK
	Version   string       // meta.Version
	PublicURL string       // config key public_url; may be empty
	Logger    *slog.Logger // nil = slog.Default()
}

// Status is the "update" object of GET /api/v1/system/about and the response
// of POST /api/v1/system/update-check.
type Status struct {
	Enabled   bool   `json:"enabled"`
	CheckedAt int64  `json:"checked_at"` // Unix ms; 0 = never checked
	Latest    string `json:"latest"`     // "" = unknown
	Available bool   `json:"available"`
	NotesURL  string `json:"notes_url"`
}

type Service struct {
	settings  Settings
	devices   Devices
	agents    Agents
	clk       clock.Clock
	gh        *ghrelease.Client
	repo      *Repo
	enabled   bool
	version   string
	publicURL string
	log       *slog.Logger

	mu          sync.Mutex // serialises checks; guards the fields below
	lastAttempt time.Time
	attempted   bool
	lastErr     error
	lastRel     *ghrelease.Release // release seen by the last attempt; nil if it failed

	flightMu  sync.Mutex           // guards flights and sigFailed
	flights   map[string]*flight   // agent file name or "sums:<version>" -> fetch in progress (see fetchOnce)
	sigFailed map[string]time.Time // version -> last failed fetchSignature

	afterCheck  func() // test hook: called after every periodic check
	joinedFetch func() // test hook: called when Upgrade waits for another caller's fetch
}

func New(o Options) *Service {
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	s := &Service{
		settings: o.Settings, devices: o.Devices, agents: o.Agents, clk: o.Clock,
		gh: o.GitHub, repo: o.Repo, enabled: o.Enabled, version: o.Version,
		publicURL: o.PublicURL, log: log, flights: map[string]*flight{}, sigFailed: map[string]time.Time{},
	}
	if o.Agents != nil {
		// ingest.Hub keeps a single callback, so registering again replaces
		// this one. This logging handler is intentionally the only one: it is
		// cheap and bounded, as UpgradeResult frames are not rate-limited.
		o.Agents.OnUpgradeResult(func(deviceID int64, r *ovpv1.UpgradeResult) {
			if r.GetOk() {
				s.log.Info("agent upgraded", "device_id", deviceID, "version", logText(r.GetVersion()))
				return
			}
			s.log.Warn("agent upgrade failed", "device_id", deviceID, "version", logText(r.GetVersion()), "error", logText(r.GetError()))
		})
	}
	return s
}

// Run performs the first check FirstCheckDelay after start and then one
// every CheckInterval until ctx is done. It returns at once when disabled.
func (s *Service) Run(ctx context.Context) {
	if !s.enabled {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-s.clk.After(FirstCheckDelay):
	}
	s.periodic(ctx)
	t := s.clk.NewTicker(CheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			s.periodic(ctx)
		}
	}
}

func (s *Service) periodic(ctx context.Context) {
	if _, err := s.check(ctx, false); err != nil {
		s.log.Warn("update check failed", "error", err)
	}
	if s.afterCheck != nil {
		s.afterCheck()
	}
}

// CheckNow asks GitHub for the latest release and stores the answer. A
// failed check leaves the stored result untouched. Checks are serialised, and
// a call arriving within ManualCheckCooldown of the previous attempt (by the
// injected clock) returns the cached status, or the previous error, without
// contacting GitHub, so concurrent or repeated calls cannot hammer the API.
func (s *Service) CheckNow(ctx context.Context) (Status, error) {
	return s.check(ctx, true)
}

func (s *Service) check(ctx context.Context, throttle bool) (Status, error) {
	if !s.enabled {
		return Status{}, ErrDisabled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.latestLocked(ctx, throttle); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

// latestRelease returns GitHub's latest release for Upgrade. It goes through
// the same lock and ManualCheckCooldown as CheckNow, so upgrades cannot hammer
// the API either: inside the cooldown it returns the release (or error) of the
// previous attempt, and a request that does reach GitHub is stored like any
// other check. It returns ErrDisabled, without contacting GitHub, when checks
// are disabled.
func (s *Service) latestRelease(ctx context.Context) (*ghrelease.Release, error) {
	if !s.enabled {
		return nil, ErrDisabled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latestLocked(ctx, true)
}

// latestLocked performs a check, or with throttle returns the cached result
// of one inside the cooldown. s.mu must be held.
func (s *Service) latestLocked(ctx context.Context, throttle bool) (*ghrelease.Release, error) {
	now := s.clk.Now()
	if throttle && s.attempted && now.Sub(s.lastAttempt) < ManualCheckCooldown {
		return s.lastRel, s.lastErr
	}
	rel, err := s.fetchAndStore(ctx, now)
	if err != nil && ctx.Err() != nil {
		// The caller gave up; that says nothing about GitHub, so don't
		// start a cooldown or cache the error.
		return nil, err
	}
	if err != nil {
		rel = nil
	}
	s.attempted, s.lastAttempt, s.lastErr, s.lastRel = true, now, err, rel
	return rel, err
}

func (s *Service) fetchAndStore(ctx context.Context, now time.Time) (*ghrelease.Release, error) {
	rel, err := s.gh.Latest(ctx)
	if err != nil {
		return nil, err
	}
	for _, kv := range [][2]string{
		{KeyLatest, rel.Version},
		{KeyNotesURL, safeNotesURL(rel.NotesURL)},
		{KeyCheckedAt, strconv.FormatInt(now.UnixMilli(), 10)},
	} {
		if err := s.settings.SetSetting(ctx, kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	return rel, nil
}

// Status reports the stored result of the last successful check.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st := Status{Enabled: s.enabled}
	latest, _, err := s.settings.GetSetting(ctx, KeyLatest)
	if err != nil {
		return st, err
	}
	notes, _, err := s.settings.GetSetting(ctx, KeyNotesURL)
	if err != nil {
		return st, err
	}
	checked, _, err := s.settings.GetSetting(ctx, KeyCheckedAt)
	if err != nil {
		return st, err
	}
	st.Latest, st.NotesURL = latest, notes
	st.CheckedAt, _ = strconv.ParseInt(checked, 10, 64)
	st.Available = latest != "" && semver.Valid(latest) && semver.Valid(s.version) && semver.Compare(latest, s.version) > 0
	return st, nil
}

// minVersion is the oldest agent version the hub serves: its own version, or
// everything for development builds.
func (s *Service) minVersion() string {
	if semver.Valid(s.version) {
		return s.version
	}
	return "0.0.0"
}

// safeNotesURL returns raw only if it is an https URL on github.com without
// userinfo; the web panel renders it as a link, so anything else (javascript:,
// data:, other hosts) is dropped.
func safeNotesURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() != "github.com" || u.Port() != "" || strings.Contains(u.Host, ":") || u.User != nil {
		return ""
	}
	return raw
}

// logText bounds agent-supplied text for logging: newlines become spaces and
// at most 200 bytes are kept.
func logText(v string) string {
	v = strings.NewReplacer("\r", " ", "\n", " ").Replace(v)
	if len(v) > 200 {
		v = strings.ToValidUTF8(v[:200], "") + "..."
	}
	return v
}
