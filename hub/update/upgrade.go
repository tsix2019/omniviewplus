package update

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/semver"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// OpError is a failure with an HTTP status and a stable machine-readable code.
type OpError struct {
	Status  int
	Code    string
	Message string
}

func (e *OpError) Error() string { return e.Code + ": " + e.Message }

func opError(status int, code, format string, args ...any) *OpError {
	return &OpError{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// UpgradeOutcome is the response of POST /api/v1/devices/{id}/upgrade.
type UpgradeOutcome struct {
	DeviceID    int64  `json:"device_id"`
	FromVersion string `json:"from_version"`
	Version     string `json:"version"`
}

// errNotLatest means a missing agent file cannot be fetched because GitHub's
// latest release is a different version or lacks the platform's archive.
var errNotLatest = errors.New("update: not in GitHub's latest release")

// errCheckFailed marks a failure to learn GitHub's latest release (network,
// API or settings store), as opposed to a failed download.
var errCheckFailed = errors.New("update check failed")

// Upgrade tells an online, binary-installed agent to upgrade itself. An empty
// version means the newest one the hub can provide; that skips pre-releases
// unless the hub itself is a pre-release, while an explicitly requested
// pre-release is allowed. Errors are *OpError except for store failures.
//
// The device's os and arch come from the agent's Hello and are untrusted: they
// are only used once they match a released agent target, and a device on any
// other platform gets agent_unavailable.
func (s *Service) Upgrade(ctx context.Context, deviceID int64, version string) (UpgradeOutcome, error) {
	dev, err := s.devices.GetDevice(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return UpgradeOutcome{}, opError(http.StatusNotFound, "not_found", "device %d does not exist", deviceID)
	}
	if err != nil {
		return UpgradeOutcome{}, fmt.Errorf("update: get device %d: %w", deviceID, err)
	}
	if dev.InstallType != installtype.Binary {
		return UpgradeOutcome{}, opError(http.StatusConflict, "managed_install",
			"this agent was installed as %q and is upgraded by its package manager or image, not by the hub", logText(dev.InstallType))
	}
	if !s.agents.Online(deviceID) {
		return UpgradeOutcome{}, opError(http.StatusConflict, "device_offline", "device %d is not connected", deviceID)
	}
	goos, arch, ok := agentPlatform(dev.OS, dev.Arch)
	if !ok {
		return UpgradeOutcome{}, opError(http.StatusNotFound, "agent_unavailable",
			"no agent is built for this device's platform %q", logText(dev.OS+"/"+dev.Arch))
	}

	target := strings.TrimPrefix(version, "v")
	if target == "" {
		target = s.defaultTarget(ctx, goos, arch)
		if target == "" {
			return UpgradeOutcome{}, opError(http.StatusConflict, "already_up_to_date", "no newer agent version is available")
		}
	}
	if !semver.Valid(target) || strings.HasPrefix(target, "v") || strings.HasPrefix(target, "V") {
		return UpgradeOutcome{}, opError(http.StatusBadRequest, "invalid_version", "%q is not a version", logText(version))
	}
	if semver.Compare(target, s.minVersion()) < 0 {
		return UpgradeOutcome{}, opError(http.StatusBadRequest, "invalid_version",
			"agent %s is older than this hub (%s) and is not offered", target, s.version)
	}
	if semver.Valid(dev.AgentVersion) && semver.Compare(target, dev.AgentVersion) <= 0 {
		return UpgradeOutcome{}, opError(http.StatusConflict, "already_up_to_date",
			"the agent already runs %s", dev.AgentVersion)
	}

	file, ok := s.repo.Lookup(target, goos, arch)
	if !ok {
		if file, err = s.fetch(ctx, target, goos, arch); err != nil {
			return UpgradeOutcome{}, err
		}
	}
	sums, sig, err := s.signatureFor(ctx, deviceID, file)
	if err != nil {
		return UpgradeOutcome{}, err
	}
	sent := s.agents.SendUpgrade(deviceID, &ovpv1.Upgrade{
		Version: file.Version,
		Url:     s.downloadURL(file.Name),
		Sha256:  file.SHA256,
		Size:    uint64(file.Size),
		Sums:    sums,
		SumsSig: sig,
	})
	if !sent {
		return UpgradeOutcome{}, opError(http.StatusConflict, "device_offline", "device %d is not connected", deviceID)
	}
	return UpgradeOutcome{DeviceID: deviceID, FromVersion: dev.AgentVersion, Version: file.Version}, nil
}

// signatureFor returns the signed SHA256SUMS and SHA256SUMS.sig to send with
// an upgrade to file (both nil when the hub has none), plan p2-07 D32/D33.
//
// A missing list is fetched from GitHub when update checks are on. A list
// that does not name file with its stored hash is 502 signature_mismatch: the
// repository holds other bytes than the release published. Without a list, an
// agent that declared upgrade.signed would refuse the push, so it gets 409
// signature_unavailable instead; older agents get the push with the sha256
// only. A hub without a release key (a development build) never sends a list.
func (s *Service) signatureFor(ctx context.Context, deviceID int64, file AgentFile) (sums, sig []byte, err error) {
	if !ghrelease.HasKey() {
		return nil, nil, nil
	}
	sums, sig, ok := s.repo.Signature(file.Version)
	if !ok && s.enabled {
		s.fetchSignature(ctx, file.Version)
		sums, sig, ok = s.repo.Signature(file.Version)
	}
	if ok {
		if ghrelease.ParseSums(sums)[file.Name] != file.SHA256 {
			s.log.Warn("stored agent file differs from its signed release",
				"file", file.Name, "sha256", file.SHA256, "listed", ghrelease.ParseSums(sums)[file.Name])
			return nil, nil, opError(http.StatusBadGateway, "signature_mismatch",
				"agent %s on this hub is not the file release %s published; see the hub log for details", file.Name, file.Version)
		}
		return sums, sig, nil
	}
	caps, err := s.devices.DeviceCapabilities(ctx, deviceID)
	if err != nil {
		return nil, nil, fmt.Errorf("update: capabilities of device %d: %w", deviceID, err)
	}
	if capability.Has(caps, capability.UpgradeSigned) {
		return nil, nil, opError(http.StatusConflict, "signature_unavailable",
			"no signed SHA256SUMS for agent %[1]s on this hub: enable update checks, or put SHA256SUMS and SHA256SUMS.sig of release %[1]s into <data_dir>/agents/%[1]s/",
			file.Version)
	}
	return nil, nil, nil
}

// agentPlatform maps a device's GOOS/GOARCH (from its Hello) to a released
// agent target; ok is false for anything else.
func agentPlatform(goos, goarch string) (string, string, bool) {
	arch := ghrelease.ArchName(goarch)
	if !ghrelease.IsAgentTarget(goos, arch) {
		return "", "", false
	}
	return goos, arch, true
}

// isPrerelease reports whether the valid semantic version v has a
// pre-release part, such as 1.0.0-rc.1.
func isPrerelease(v string) bool {
	v, _, _ = strings.Cut(v, "+") // build metadata may contain "-"
	return strings.Contains(v, "-")
}

// defaultTarget picks the newest version the hub can offer for goos/arch:
// the newest one in the repository, or the latest release seen by the update
// check when that is newer and not older than the hub. Pre-releases are only
// considered when the hub itself is one. "" means nothing is known.
func (s *Service) defaultTarget(ctx context.Context, goos, arch string) string {
	pre := semver.Valid(s.version) && isPrerelease(s.version)
	best := ""
	for _, f := range s.repo.List(s.minVersion()) { // ascending, so the last match wins
		if f.OS == goos && f.Arch == arch && (pre || !isPrerelease(f.Version)) {
			best = f.Version
		}
	}
	if !s.enabled {
		return best
	}
	latest, _, err := s.settings.GetSetting(ctx, KeyLatest)
	if err == nil && semver.Valid(latest) && (pre || !isPrerelease(latest)) &&
		semver.Compare(latest, s.minVersion()) >= 0 &&
		(best == "" || semver.Compare(latest, best) > 0) {
		best = latest
	}
	return best
}

// fetch gets a missing agent binary from GitHub. Only the latest release
// reported by the GitHub API can be fetched, and only when update checks are
// enabled. Concurrent calls for the same file share one download.
func (s *Service) fetch(ctx context.Context, version, goos, arch string) (AgentFile, error) {
	unavailable := opError(http.StatusNotFound, "agent_unavailable",
		"agent %s for %s/%s is not available on this hub", version, goos, arch)
	if !s.enabled {
		return AgentFile{}, unavailable
	}
	file, err := s.fetchOnce(ctx, AgentFileName(version, goos, arch), func(ctx context.Context) (AgentFile, error) {
		rel, err := s.latestRelease(ctx)
		if err != nil {
			return AgentFile{}, fmt.Errorf("%w: %w", errCheckFailed, err)
		}
		// Exact match: the file stored is named after rel.Version, which must
		// be the version asked for.
		if rel.Version != version {
			return AgentFile{}, errNotLatest
		}
		if _, ok := rel.Assets[ghrelease.ArchiveName("ovp-agent", rel.Version, goos, arch)]; !ok {
			return AgentFile{}, errNotLatest
		}
		return s.repo.Fetch(ctx, s.gh, rel, goos, arch)
	})
	switch {
	case errors.Is(err, errNotLatest):
		return AgentFile{}, unavailable
	case err != nil:
		// The detail (which may name local paths) goes to the log only. A
		// caller that gave up is not a hub problem, so it is not a warning.
		level := slog.LevelWarn
		if ctx.Err() != nil {
			level = slog.LevelDebug
		}
		s.log.Log(ctx, level, "agent download failed", "version", version, "os", goos, "arch", arch, "error", err)
		msg := fmt.Sprintf("could not download or verify agent %s; see the hub log for details", version)
		if errors.Is(err, errCheckFailed) {
			msg = "update check failed; see the hub log for details"
		}
		return AgentFile{}, opError(http.StatusBadGateway, "download_failed", "%s", msg)
	}
	return file, nil
}

// flight is one fetch in progress; done is closed once file and err are set.
type flight struct {
	done chan struct{}
	file AgentFile
	err  error
	// abandoned: the fetch failed because its caller's context ended, which
	// says nothing about GitHub, so waiters that are still live retry.
	abandoned bool
}

// fetchOnce runs do for name unless another caller already is, in which case
// it waits for and returns that caller's result. If that caller gave up (its
// context ended) while this one has not, this caller tries again itself.
func (s *Service) fetchOnce(ctx context.Context, name string, do func(context.Context) (AgentFile, error)) (AgentFile, error) {
	for {
		s.flightMu.Lock()
		if fl, ok := s.flights[name]; ok {
			s.flightMu.Unlock()
			if s.joinedFetch != nil {
				s.joinedFetch()
			}
			select {
			case <-ctx.Done():
				return AgentFile{}, ctx.Err()
			case <-fl.done:
			}
			if fl.abandoned && ctx.Err() == nil {
				continue
			}
			return fl.file, fl.err
		}
		fl := &flight{done: make(chan struct{})}
		s.flights[name] = fl
		s.flightMu.Unlock()

		func() {
			defer func() {
				s.flightMu.Lock()
				delete(s.flights, name)
				s.flightMu.Unlock()
				close(fl.done)
			}()
			fl.err = errors.New("update: fetch aborted") // seen by waiters if do panics
			fl.file, fl.err = do(ctx)
			fl.abandoned = fl.err != nil && ctx.Err() != nil
		}()
		return fl.file, fl.err
	}
}

// downloadURL is the address an agent downloads name from: absolute when the
// hub knows its public URL, otherwise a path the agent resolves against its
// own hub address.
func (s *Service) downloadURL(name string) string {
	return strings.TrimRight(s.publicURL, "/") + "/dl/" + name
}
