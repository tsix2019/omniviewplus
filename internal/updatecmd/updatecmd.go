// Package updatecmd implements "ovp-hub update" and "ovp-agent update".
package updatecmd

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/semver"
)

const (
	hubBinary = "ovp-hub"
	agentsDir = "agents"
	// tmpPrefix names every temporary file and directory of an update. It
	// starts with "." so no temporary name can pass
	// ghrelease.ParseAgentFileName, which the hub's agent import relies on.
	tmpPrefix = ".ovp-update-"
)

type Options struct {
	Binary      string // "ovp-hub" or "ovp-agent"
	Current     string // meta.Version
	CheckOnly   bool   // --check
	Enabled     bool   // OVP_UPDATE_CHECK
	InstallType string // installtype.Detect()
	UpgradeHint string // command that upgrades a package-managed install; may be empty
	GitHub      *ghrelease.Client
	ExePath     string // resolved path of the running executable
	GOOS        string // runtime.GOOS
	GOARCH      string // runtime.GOARCH
	Out         io.Writer
	Replace     func(newPath, wantVersion string) error // selfupdate.Replace
}

// EnabledFromEnv interprets OVP_UPDATE_CHECK; unset or unparsable means true.
func EnabledFromEnv(v string) bool {
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	return err != nil || b
}

// Run checks GitHub for a newer release and, unless told otherwise, replaces
// the running executable with it. It returns the process exit code.
//
// Only versions are printed, never download URLs: the mirror prefix is user
// config and may carry credentials.
func Run(ctx context.Context, o Options) int {
	if !o.Enabled {
		fmt.Fprintln(o.Out, "Update checks are disabled (OVP_UPDATE_CHECK=false); nothing was sent.")
		return 1
	}
	rel, err := o.GitHub.Latest(ctx)
	if err != nil {
		fmt.Fprintf(o.Out, "Could not check for updates: %v\n", err)
		return 1
	}
	fmt.Fprintf(o.Out, "Current version: %s\n", o.Current)
	fmt.Fprintf(o.Out, "Latest version:  %s\n", rel.Version)

	released := semver.Valid(o.Current)
	if released && semver.Compare(rel.Version, o.Current) <= 0 {
		fmt.Fprintf(o.Out, "%s is up to date.\n", o.Binary)
		return 0
	}
	fmt.Fprintf(o.Out, "Release notes:   %s\n", rel.NotesURL)

	switch {
	case o.CheckOnly && !released:
		return 0
	// Docker and package-managed installs go on to their own guidance, which
	// neither downloads nor replaces anything.
	case o.CheckOnly && o.InstallType != installtype.Docker && o.InstallType != installtype.Package:
		fmt.Fprintf(o.Out, "Run `%s update` to upgrade.\n", o.Binary)
		return 0
	case !released:
		fmt.Fprintf(o.Out, "This is a development build (%s); it does not replace itself.\n", o.Current)
		return 1
	case o.InstallType == installtype.Docker:
		image := "ghcr.io/" + o.GitHub.Repo + "-" + strings.TrimPrefix(o.Binary, "ovp-")
		fmt.Fprintf(o.Out, "This is a Docker install. Upgrade with:\n  docker pull %s:%s\nthen recreate the container.\n", image, rel.Version)
		return 0
	case o.InstallType == installtype.Package:
		if o.UpgradeHint != "" {
			fmt.Fprintf(o.Out, "This %s was installed by a package manager. Upgrade it with:\n  %s\n", o.Binary, o.UpgradeHint)
		} else {
			fmt.Fprintf(o.Out, "This %s was installed by a package manager. Upgrade it with that package manager.\n", o.Binary)
		}
		return 0
	}

	agentsErr, err := install(ctx, o, rel)
	if err != nil {
		fmt.Fprintf(o.Out, "Update failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(o.Out, "Updated %s %s -> %s.\n", o.Binary, o.Current, rel.Version)
	if agentsErr != nil {
		fmt.Fprintf(o.Out, "Warning: %s was updated, but its bundled agent binaries could not be installed (%v). The new hub fetches agent binaries from GitHub on demand.\n", o.Binary, agentsErr)
	}
	fmt.Fprintln(o.Out, "Restart the service to run the new version. The previous binary is kept as a .bak file and is restored automatically if the new one fails to start.")
	return 0
}

// install downloads and verifies the release archive for this platform,
// unpacks it, hands the new executable to Replace and, only once Replace has
// succeeded, installs the hub's bundled agents. err reports a failed update;
// agentsErr reports bundled agents that could not be installed after the
// binary was replaced, which does not fail the update. If Replace fails, no
// agent file is written, so the old hub never imports or serves new-version
// agents.
//
// All work happens in one private directory created next to the executable
// and removed on every return. It has to be there: selfupdate.Replace renames
// newPath over the executable and requires it to be in the executable's own
// directory, so the new binary is finally moved (renamed, on the same
// filesystem) from the private directory to a temporary name beside the
// executable.
func install(ctx context.Context, o Options, rel *ghrelease.Release) (agentsErr, err error) {
	// Run already stops for development builds and releases that are not
	// newer; never replace the binary with an older or equal version.
	if !semver.Valid(o.Current) || semver.Compare(rel.Version, o.Current) <= 0 {
		return nil, fmt.Errorf("refusing to replace version %s with %s", o.Current, rel.Version)
	}
	if !filepath.IsAbs(o.ExePath) {
		return nil, fmt.Errorf("executable path %q is not absolute", o.ExePath)
	}
	exeDir := filepath.Dir(o.ExePath)
	removeStale(exeDir)
	removeStale(filepath.Join(exeDir, agentsDir))
	tmp, err := os.MkdirTemp(exeDir, tmpPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("cannot write to %s (run as a user that may modify the installation): %w", exeDir, err)
	}
	defer os.RemoveAll(tmp)

	// The asset name carries rel.Version, which comes from the GitHub API and
	// never from the mirror, so an older signed archive cannot be replayed.
	asset := ghrelease.ArchiveName(o.Binary, rel.Version, o.GOOS, ghrelease.ArchName(o.GOARCH))
	archive := filepath.Join(tmp, asset)
	if err := o.GitHub.Download(ctx, rel, asset, archive); err != nil {
		return nil, err
	}
	unpacked := filepath.Join(tmp, "x")
	names, err := extractOwn(archive, unpacked)
	if err != nil {
		return nil, err
	}
	// The executable must be exactly BinaryName at the archive root.
	binName := ghrelease.BinaryName(o.Binary, o.GOOS)
	newBin := filepath.Join(unpacked, binName)
	if fi, err := os.Lstat(newBin); !slices.Contains(names, binName) || err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s does not contain %s", asset, binName)
	}

	staged, err := stage(newBin, exeDir, o.GOOS)
	if err != nil {
		return nil, err
	}
	defer os.Remove(staged) // gone already if Replace moved it into place
	if err := o.Replace(staged, rel.Version); err != nil {
		return nil, err
	}

	// The hub archive bundles agent binaries; keep them next to the executable
	// so the new hub imports them on its next start. They stay in the private
	// directory until here, so a failed Replace never installs them.
	if o.Binary == hubBinary {
		return installAgents(unpacked, exeDir, rel.Version, names), nil
	}
	return nil, nil
}

// removeStale deletes leftovers of an interrupted earlier update in dir:
// regular files and directories whose names start with tmpPrefix. Symbolic
// links and other entries are left alone and never followed, and dir itself
// must be a real directory; os.RemoveAll removes links inside a directory
// rather than following them. Errors are ignored: leftovers are only untidy.
func removeStale(dir string) {
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), tmpPrefix) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		fi, err := os.Lstat(p)
		switch {
		case err != nil:
		case fi.Mode().IsRegular():
			os.Remove(p)
		case fi.IsDir():
			os.RemoveAll(p)
		}
	}
}

// stage moves the new executable from the private directory to a fresh
// temporary name in exeDir and makes it executable. The name keeps ".exe" on
// Windows so that Replace can test-run it.
func stage(src, exeDir, goos string) (string, error) {
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	f, err := os.CreateTemp(exeDir, tmpPrefix+"*"+ext)
	if err != nil {
		return "", fmt.Errorf("stage the new binary: %w", err)
	}
	name := f.Name()
	f.Close()
	if err := os.Rename(src, name); err != nil {
		os.Remove(name)
		return "", fmt.Errorf("stage the new binary: %w", err)
	}
	if err := os.Chmod(name, 0o755); err != nil {
		os.Remove(name)
		return "", fmt.Errorf("stage the new binary: %w", err)
	}
	return name, nil
}

// installAgents copies the agent binaries bundled in a hub release into the
// agents/ directory next to the executable. Only regular files directly under
// agents/ in the archive whose names pass ghrelease.ParseAgentFileName with
// this release's version are copied; everything else is ignored.
//
// Symbolic links are never followed: agents/ must be a real directory (it is
// created with mode 0755 if missing), and a link under a final name is
// replaced by the rename, not written through. Each file is written to a
// temporary name, synced and renamed into place, then the directory is
// synced.
func installAgents(unpacked, exeDir, version string, names []string) error {
	var bundled []string
	for _, name := range names {
		dir, base := path.Split(name)
		if dir != agentsDir+"/" {
			continue
		}
		if v, _, _, ok := ghrelease.ParseAgentFileName(base); ok && v == version {
			bundled = append(bundled, base)
		}
	}
	if len(bundled) == 0 {
		return nil
	}

	where := filepath.Join(exeDir, agentsDir)
	root, err := os.OpenRoot(exeDir)
	if err != nil {
		return fmt.Errorf("install bundled agents: %w", err)
	}
	defer root.Close()
	if err := root.Mkdir(agentsDir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("install bundled agents: %w", err)
	}
	fi, err := root.Lstat(agentsDir)
	if err != nil {
		return fmt.Errorf("install bundled agents: %w", err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("install bundled agents: %s is not a directory", where)
	}
	syncDir(root) // make a newly created agents/ durable
	dst, err := root.OpenRoot(agentsDir)
	if err != nil {
		return fmt.Errorf("install bundled agents: %w", err)
	}
	defer dst.Close()
	// agents/ must still be the directory checked above, not something
	// swapped in between the check and the open.
	if opened, err := dst.Stat("."); err != nil || !os.SameFile(fi, opened) {
		return fmt.Errorf("install bundled agents: %s changed while it was opened", where)
	}

	for _, name := range bundled {
		if err := writeFile(dst, name, filepath.Join(unpacked, agentsDir, name)); err != nil {
			return fmt.Errorf("install bundled agent %s: %w", name, err)
		}
	}
	syncDir(dst)
	return nil
}

// writeFile durably copies src to name inside dir: a fresh temporary file is
// created exclusively, filled, synced and renamed over name.
func writeFile(dir *os.Root, name, src string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := tmpPrefix + rand.Text()
	out, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			dir.Remove(tmp)
		}
	}()
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return dir.Rename(tmp, name)
}

// syncDir flushes the entries of the directory r is rooted at. Errors are
// ignored because not every platform or filesystem supports it (Windows does
// not), as in selfupdate and hub/update.
func syncDir(r *os.Root) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := r.Open("."); err == nil {
		d.Sync()
		d.Close()
	}
}
