package installtype

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// Package managers that install the release archives without any place to
// set OVP_INSTALL_TYPE. They are recognised by where they put the binary.
const (
	ManagerHomebrew = "homebrew"
	ManagerScoop    = "scoop"
	ManagerWinGet   = "winget"
)

// MarkerSuffix is appended to the path of an executable to name the file
// that records which package manager the executable was copied from. On
// Windows "ovp-agent install" writes it next to the copy the service runs.
// Elsewhere no package-manager copy runs as a service (Homebrew ships only
// the command-line tool), so the marker is not read there.
const MarkerSuffix = ".managed-by"

// maxMarkerSize bounds how much of a marker file is read.
const maxMarkerSize = 64

// wingetIDs maps a binary to its WinGet package identifier.
var wingetIDs = map[string]string{"ovp-agent": "tsix2019.OmniViewPlusAgent"}

// executable returns the running binary with symlinks resolved. Tests replace it.
var executable = selfupdate.Executable

func known(manager string) bool {
	return manager == ManagerHomebrew || manager == ManagerScoop || manager == ManagerWinGet
}

// ManagerFromPath recognises the directory layout of a package manager in
// the path of an executable (with its symlinks resolved). It returns "" for
// any other path.
func ManagerFromPath(exe string) string {
	p := strings.ReplaceAll(exe, `\`, "/")
	// <prefix>/Caskroom/<cask>/<version>/ and <prefix>/Cellar/<formula>/<version>/bin/
	if strings.Contains(p, "/Caskroom/") || strings.Contains(p, "/Cellar/") {
		return ManagerHomebrew
	}
	lower := strings.ToLower(p)
	switch {
	// <scoop root>\apps\<app>\<version or "current">\
	case strings.Contains(lower, "/scoop/apps/"):
		return ManagerScoop
	// ...\WinGet\Packages\<id>_<source>\ and the ...\WinGet\Links\ symlinks
	case strings.Contains(lower, "/winget/packages/"), strings.Contains(lower, "/winget/links/"):
		return ManagerWinGet
	}
	return ""
}

// ReadMarker returns the package manager recorded next to exe, or "" when
// there is no record or it names a manager this build does not know.
//
// The record must be a regular file and only its first maxMarkerSize bytes
// are read: a symbolic link, a FIFO or a device planted next to an
// executable in a shared directory is no record and can neither redirect nor
// block the read. Lstat rejects them before the open; O_NONBLOCK keeps a
// FIFO swapped in after the check from blocking the open, and the open file
// must still be the regular file that was checked.
func ReadMarker(exe string) string {
	path := exe + MarkerSuffix
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !opened.Mode().IsRegular() || !os.SameFile(fi, opened) {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, maxMarkerSize))
	if m := strings.TrimSpace(string(b)); known(m) {
		return m
	}
	return ""
}

// WriteMarker records next to exe that it was copied from the given package
// manager. An empty manager removes the record.
//
// The record is written to a fresh temporary file in the same directory,
// synced and renamed into place, so a symbolic link or anything else already
// at its name is replaced, never written through, even when an
// administrator writes into a directory another account may write to.
func WriteMarker(exe, manager string) (err error) {
	path := exe + MarkerSuffix
	if manager == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if !known(manager) {
		return fmt.Errorf("installtype: unknown package manager %q", manager)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	_, err = f.WriteString(manager + "\n")
	if err == nil {
		err = f.Chmod(0o644)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ManagerOf returns the package manager that owns exe: on Windows the one
// recorded next to it, otherwise the one its path belongs to, otherwise "".
func ManagerOf(exe string) string {
	if runtime.GOOS == "windows" {
		if m := ReadMarker(exe); m != "" {
			return m
		}
	}
	return ManagerFromPath(exe)
}

// DetectManager returns the package manager that owns the running binary.
func DetectManager() string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	return ManagerOf(exe)
}

// UpgradeCommand returns the command that upgrades binary with the given
// package manager, or "" when there is none to suggest.
func UpgradeCommand(manager, binary string) string {
	switch manager {
	case ManagerHomebrew:
		return "brew upgrade --cask " + binary
	case ManagerScoop:
		return "scoop update " + binary
	case ManagerWinGet:
		if id := wingetIDs[binary]; id != "" {
			return "winget upgrade --id " + id
		}
	}
	return ""
}
