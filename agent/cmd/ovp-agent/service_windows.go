//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/state"
	"github.com/tsix2019/omniviewplus/internal/childenv"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	binaryName = "ovp-agent.exe"
	// serviceAccount is the service's virtual account (spec 7.7). Unlike
	// LocalService, which many Windows services share, only this service
	// runs as it, so the ACLs below grant nothing to any other service.
	// Windows manages its password and grants it the right to log on as a
	// service when the service is configured.
	serviceAccount = `NT SERVICE\` + serviceName
	restartDelay   = 5 * time.Second
	failureReset   = 24 * 60 * 60 // seconds without a failure before the failure count resets
	stopTimeout    = 30 * time.Second
	stopPoll       = 300 * time.Millisecond

	// sidLocalService is the account of earlier versions; a reinstall
	// removes its grant on the program directory. Well-known SIDs keep
	// icacls independent of the display language.
	sidLocalService = "*S-1-5-19"

	// trustedInstallerSID is NT SERVICE\TrustedInstaller, owner of system folders.
	trustedInstallerSID = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
)

var (
	// serviceSID is the SID of serviceAccount, derived from the service name,
	// so it can be used before the service exists.
	serviceSID = state.ServiceSID(serviceName)

	// configSDDL protects the configuration file, which holds tokens: full
	// control for SYSTEM, Administrators and the owner (the administrator who
	// ran install), read-only for the service account, nothing for anyone else.
	configSDDL = "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FR;;;" + serviceSID + ")(A;;FA;;;OW)"
)

// withServiceAccount returns c set to run as serviceAccount. A virtual
// account takes no password, and the unrestricted service SID type puts the
// service SID in the service's token.
func withServiceAccount(c mgr.Config) mgr.Config {
	c.ServiceStartName = serviceAccount
	c.Password = ""
	c.SidType = windows.SERVICE_SID_TYPE_UNRESTRICTED
	return c
}

// programDirACL returns the icacls calls (arguments without the program)
// that let the service account modify dir, which the self-upgrade needs to
// rename and replace the binary there, and that take away the LocalService
// grant an earlier version made. A managed install (a package manager's
// copy) never upgrades itself, so there the service account may only read
// and run: the package manager record next to the binary then stays an
// administrator's, and the service cannot remove it.
func programDirACL(dir string, managed bool) [][]string {
	perm := "M"
	if managed {
		perm = "RX"
	}
	return [][]string{
		{dir, "/grant:r", "*" + serviceSID + ":(OI)(CI)" + perm},
		{dir, "/remove:g", sidLocalService},
	}
}

// Seams for tests: the service manager connection and the owner lookup and
// change.
var (
	connectSCM            = mgr.Connect
	fileOwner             = ownerOf
	handOver              = handOverNoFollow
	takeDirOwner          = takeDirOwnerNoFollow
	restrictStateDir      = state.RestrictDir
	enableOwnerPrivileges = enablePrivileges
	createEntryHandle     = windows.CreateFile
	setEntrySecurity      = windows.SetSecurityInfo
	setACL                = icacls
)

// administratorsSID is BUILTIN\Administrators, which install makes the owner
// of the state directory and its files.
const administratorsSID = "S-1-5-32-544"

func init() {
	installService = func(cfg *config.Config, exe string, _ bool) (string, error) { return installWindowsService(cfg, exe) }
	uninstallService = uninstallWindowsService
	checkPrivileges = func(exe string, c privCheck) (string, error) {
		return windowsPreflight(exe, filepath.Dir(windowsBinaryPath(os.Getenv("ProgramFiles"))),
			windows.GetCurrentProcessToken().IsElevated(), c)
	}
}

// windowsBinaryPath is the install location of spec section 7.7:
// %ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe.
func windowsBinaryPath(programFiles string) string {
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	return filepath.Join(programFiles, meta.Name, "agent", binaryName)
}

// windowsPreflight runs before install, uninstall, update and diagnose.
// install and uninstall need an elevated prompt. The service account may
// modify the program directory (for the self-upgrade), so an elevated run of
// a binary from there is refused unless --force is given (see privCheck): a
// compromised service could have replaced it, as on Unix. After an install
// from Scoop or WinGet it may only read the directory (programDirACL); the
// refusal stands anyway, and the advice points at the package manager's
// binary, which is the one to install from. Without elevation
// update and diagnose run with the rights of their user and are not checked.
func windowsPreflight(exe, binDir string, elevated bool, c privCheck) (warning string, err error) {
	if !elevated {
		if c.needAdmin {
			return "", errors.New("managing the service needs administrator rights; run the command again from an elevated prompt")
		}
		return "", nil
	}
	if !within(filepath.Clean(exe), binDir) {
		return "", nil
	}
	problem := fmt.Sprintf("the %s account may modify %s", serviceAccount, binDir)
	if c.force {
		return fmt.Sprintf("warning: --force: running %s as administrator although %s", exe, problem), nil
	}
	advice := "Run install.ps1 again instead, which downloads and verifies a fresh copy; for an install from Scoop or WinGet, run install with the package manager's ovp-agent."
	switch c.cmd {
	case "uninstall":
		advice = `Remove the agent with "install.ps1 -Uninstall" instead, which does not run the installed binary.`
	case "diagnose":
		// Without elevation config.yaml cannot be read: only administrators
		// and the service may. diagnose needs no token, so an empty
		// configuration does.
		advice = fmt.Sprintf(`Run it from a prompt that is not elevated instead, with an empty configuration, since only administrators may read config.yaml: "& %s diagnose --config NUL" in PowerShell (add --collectors if config.yaml sets them).`,
			psQuote(exe))
	}
	return "", fmt.Errorf("refusing to run %s as administrator: %s so that the agent can upgrade itself (unless Scoop or WinGet installed it), "+
		"so a compromised service may have replaced the file, and whatever it holds now would run with administrator rights. %s "+
		"If you have checked this file yourself, run the command again with --force", exe, problem, advice)
}

// within reports whether p is dir or lies below it, ignoring letter case.
func within(p, dir string) bool {
	return strings.EqualFold(p, dir) || len(p) > len(dir) && strings.EqualFold(p[:len(dir)+1], dir+`\`)
}

// checkWindowsPaths refuses configuration and state paths that install must
// not secure: install makes the state directory private to the service, so
// it may not be a volume root or a system directory, and neither path may
// lie in the program directory, which the service account may modify.
func checkWindowsPaths(cfgPath, stateDir, binDir, systemRoot string) error {
	for _, p := range []struct{ what, path string }{{"configuration file", cfgPath}, {"state directory", stateDir}} {
		if !filepath.IsAbs(p.path) || filepath.Clean(p.path) != p.path {
			return fmt.Errorf("the %s path %q must be absolute and clean", p.what, p.path)
		}
	}
	if filepath.Dir(stateDir) == stateDir || systemRoot != "" && within(stateDir, systemRoot) {
		return fmt.Errorf("the state directory %s is a system directory; use a directory of its own such as %s", stateDir, config.DefaultStateDir())
	}
	if within(stateDir, binDir) || within(binDir, stateDir) || within(cfgPath, binDir) {
		return fmt.Errorf("the configuration file %s and the state directory %s must be separate from %s", cfgPath, stateDir, binDir)
	}
	return nil
}

// checkDedicated refuses an existing state directory that holds anything but
// the agent's own files: install makes the directory private to the service.
func checkDedicated(stateDir, cfgPath string) error {
	entries, err := os.ReadDir(stateDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		own := name == "state.json" || name == "machine-id" ||
			(strings.HasPrefix(name, "state.json.") || strings.HasPrefix(name, "machine-id.")) && strings.HasSuffix(name, ".tmp") ||
			strings.EqualFold(filepath.Join(stateDir, name), cfgPath)
		if !own {
			return fmt.Errorf("the state directory %s contains %s, which is not the agent's; use a directory of its own such as %s",
				stateDir, name, config.DefaultStateDir())
		}
	}
	return nil
}

// ownerOf returns the owner of a file or directory.
func ownerOf(path string) (*windows.SID, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return nil, err
	}
	owner, _, err := sd.Owner()
	return owner, err
}

// trustedOwner reports whether sid is SYSTEM, Administrators,
// TrustedInstaller, the agent's service account or the user running this
// process. LocalService is not trusted: other services run as it too.
func trustedOwner(sid *windows.SID) bool {
	switch sid.String() {
	case "S-1-5-18", "S-1-5-32-544", serviceSID, trustedInstallerSID:
		return true
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && sid.Equals(user.User.Sid)
}

// checkOwners refuses path when it, or a directory above it, belongs to any
// other account: its owner can change its DACL, and through it read or swap
// what install writes there. Any user may create folders in %ProgramData%,
// for instance, so OmniViewPlus\agent could exist before install runs.
// Missing components and the volume root are skipped.
func checkOwners(path string, owner func(string) (*windows.SID, error)) error {
	root := filepath.VolumeName(path) + `\`
	for p := path; p != root && p != filepath.Dir(p); p = filepath.Dir(p) {
		sid, err := owner(p)
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read the owner of %s: %w", p, err)
		}
		if !trustedOwner(sid) {
			return fmt.Errorf("%s belongs to %s, not to an administrator; remove it and run install again", p, accountName(sid))
		}
	}
	return nil
}

func accountName(sid *windows.SID) string {
	account, domain, _, err := sid.LookupAccount("")
	if err != nil {
		return sid.String()
	}
	return domain + `\` + account
}

func securityAttributes(sddl string) (*windows.SecurityAttributes, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

// secureStateDir gives the state directory the protected DACL of agent/state
// (state.DirSDDL), so that the service can write it and ordinary users cannot
// read it. A missing directory is created with that DACL in place; the owners
// are checked (again: the directory may have appeared since validateInstall)
// before an existing directory gets it.
func secureStateDir(dir string) error {
	sa, err := securityAttributes(state.DirSDDL)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(p, sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("the state directory %s is not a directory", dir)
	}
	if err := checkOwners(dir, fileOwner); err != nil {
		return err
	}
	// The DACL comes first: an earlier version's DACL let LocalService
	// add, rename and link entries in dir. From here on it cannot create
	// an entry in dir or rename one into it. It can still delete an entry
	// it owns, or move one out to a directory it may write, until that
	// entry is handed over; giveToAdministrators skips an entry that is
	// gone. The hand-over also empties each entry's own DACL, and the
	// second RestrictDir then gives every entry the inherited entries of
	// this DACL.
	if err := restrictStateDir(dir); err != nil {
		return err
	}
	if err := giveToAdministrators(dir, false); err != nil {
		return err
	}
	return restrictStateDir(dir)
}

// giveToAdministrators makes Administrators the owner of dir and of its
// direct children, and leaves each of them only the DACL entries it
// inherits. A service installed by an earlier version ran as LocalService,
// which owns the files it wrote there, the token in state.json included;
// through the OWNER RIGHTS entry of state.DirSDDL their owner has full
// control, and as owner it may also have rewritten their DACLs (protected,
// or with explicit entries of its own), which a later RestrictDir of the
// directory would not remove. Either way every service running as
// LocalService would keep the files. The service account creates its
// files anew when it saves.
//
// Nothing deeper is walked: the agent writes no subdirectories, and one
// that LocalService owned could be rearranged (a directory swapped for a
// junction) between a check and the descent. Each child is changed through
// a handle on the entry itself (handOverNoFollow), so a link is handed over,
// never what it points to. The directory itself only changes owner
// (takeDirOwnerNoFollow) and keeps the protected DACL set just before. An entry deleted or moved away meanwhile (its
// owner may still do that) is skipped. The take-ownership, backup and
// restore privileges are enabled for the change, so that a child whose DACL
// denies Administrators can still be opened and taken. With ownerOnly the
// children only change owner too, keeping their DACLs (the program
// directory of a managed install, see placeServiceBinary).
func giveToAdministrators(dir string, ownerOnly bool) error {
	admins, err := windows.StringToSid(administratorsSID)
	if err != nil {
		return err
	}
	revert, err := enableOwnerPrivileges()
	if err != nil {
		return fmt.Errorf("enable the privileges to change owners: %w", err)
	}
	defer revert()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	paths := []string{dir}
	for _, e := range entries {
		paths = append(paths, filepath.Join(dir, e.Name()))
	}
	for i, p := range paths {
		// The directory keeps the protected DACL restrictStateDir has just
		// set; only its owner changes. Emptying its DACL as for the children
		// would let it inherit from its parent (ProgramData grants Users read
		// and create access), opening the token to every local user and the
		// directory to new entries until the DACL is applied again.
		hand := handOver
		if i == 0 || ownerOnly {
			hand = takeDirOwner
		}
		err := hand(p, admins)
		if i > 0 && (errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)) {
			continue
		}
		if err != nil {
			return fmt.Errorf("hand %s over to Administrators: %w", p, err)
		}
	}
	return nil
}

// enablePrivileges enables SeTakeOwnershipPrivilege, SeBackupPrivilege and
// SeRestorePrivilege in the process token, as far as the token holds them (an elevated
// administrator's does), and returns a function that puts the previous
// state back. A privilege the token lacks is no error: the owner change
// then needs READ_CONTROL, WRITE_DAC and WRITE_OWNER from the DACL.
func enablePrivileges() (revert func(), err error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return nil, err
	}
	var previous []windows.Tokenprivileges
	revert = func() {
		for i := len(previous) - 1; i >= 0; i-- {
			windows.AdjustTokenPrivileges(token, false, &previous[i], 0, nil, nil)
		}
		token.Close()
	}
	for _, name := range []string{"SeTakeOwnershipPrivilege", "SeBackupPrivilege", "SeRestorePrivilege"} {
		var luid windows.LUID
		n, err := windows.UTF16PtrFromString(name)
		if err == nil {
			err = windows.LookupPrivilegeValue(nil, n, &luid)
		}
		if err != nil {
			revert()
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		set := windows.Tokenprivileges{PrivilegeCount: 1}
		set.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
		var prev windows.Tokenprivileges
		var size uint32
		if err := windows.AdjustTokenPrivileges(token, false, &set, uint32(unsafe.Sizeof(prev)), &prev, &size); err != nil {
			revert()
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		// prev lists the privilege only when it changed; nothing to undo
		// otherwise (ERROR_NOT_ALL_ASSIGNED: the token lacks it).
		if prev.PrivilegeCount > 0 {
			previous = append(previous, prev)
		}
	}
	return revert, nil
}

// handOverNoFollow makes owner the owner of path and replaces its DACL by
// an empty, unprotected one, in one call on a handle on path itself: a
// symlink or junction there is changed, not what it points to. With the
// DACL empty and no longer protected, the entry keeps only the entries it
// inherits from its directory; whatever a former owner wrote into it
// (explicit entries, or a protected DACL that shuts the inherited ones out)
// is gone, and with it that owner's way to take the entry back (full
// control includes WRITE_DAC and WRITE_OWNER). The handle is opened with
// backup semantics, so that with SeBackupPrivilege and SeRestorePrivilege
// enabled (enablePrivileges) the DACL being replaced cannot refuse it.
func handOverNoFollow(path string, owner *windows.SID) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	empty, err := windows.SecurityDescriptorFromString("D:")
	if err != nil {
		return err
	}
	dacl, _, err := empty.DACL()
	if err != nil {
		return err
	}
	h, err := createEntryHandle(p, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return setEntrySecurity(h, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}

// takeDirOwnerNoFollow makes owner the owner of the directory path without
// touching its DACL, on a handle on path itself (a link there is changed, not
// followed). With SeTakeOwnershipPrivilege or SeRestorePrivilege enabled
// (enablePrivileges), WRITE_OWNER is granted whatever the DACL says.
func takeDirOwnerNoFollow(path string, owner *windows.SID) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := createEntryHandle(p, windows.WRITE_OWNER,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return setEntrySecurity(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, owner, nil, nil, nil)
}

// writeConfig saves the configuration with the DACL of configSDDL. An
// existing file is deleted and the new one is created with that DACL in
// place, so no other account can hold it open when the tokens are written.
func writeConfig(cfg *config.Config) error {
	dir := filepath.Dir(cfg.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := checkOwners(dir, fileOwner); err != nil {
		return err
	}
	if err := os.Remove(cfg.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("replace the configuration file: %w", err)
	}
	sa, err := securityAttributes(configSDDL)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(cfg.Path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return fmt.Errorf("create the configuration file %s: %w", cfg.Path, err)
	}
	windows.CloseHandle(h)
	return cfg.Save(cfg.Path)
}

// placeBinary copies the running executable to dst unless it already is dst.
// The service must be stopped: Windows does not replace a running program.
// The temporary file gets a fresh name and is created exclusively, because
// the service account may modify the directory. The source is opened once
// and copied from that handle, so the file compared with dst is the one
// copied.
func placeBinary(exe, dst string) error {
	if strings.EqualFold(filepath.Clean(exe), filepath.Clean(dst)) {
		return nil
	}
	src, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer src.Close()
	a, err := src.Stat()
	if err != nil {
		return err
	}
	if !a.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", exe)
	}
	if b, err := os.Stat(dst); err == nil && os.SameFile(a, b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.new")
	if err != nil {
		return err
	}
	_, werr := io.Copy(tmp, src)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// placeServiceBinary copies exe to bin, the binary the service runs, and
// sets the program directory's ACL. Scoop and WinGet keep their binary in
// the installing user's profile, so the service runs a copy, whose path no
// longer shows the package manager: the record written next to it keeps the
// copy a managed install that never replaces itself (internal/installtype).
// It comes from exe's path or, when install runs from the service copy
// itself (which windowsPreflight allows only with --force), from that copy's
// record; a record next to any other binary is not trusted, since whoever may
// write there could plant one. A plain download removes the record.
func placeServiceBinary(exe, bin string) error {
	manager := installtype.ManagerFromPath(exe)
	if manager == "" && strings.EqualFold(filepath.Clean(exe), filepath.Clean(bin)) {
		manager = installtype.ReadMarker(bin)
	}
	// Without a record the service account may modify the directory, so
	// that the self-upgrade can rename files next to the executable.
	if err := placeBinary(exe, bin); err != nil {
		return fmt.Errorf("install the binary to %s: %w", bin, err)
	}
	// A backup left by an earlier upgrade would count as an upgrade that
	// awaits confirmation (upgrade.RollBackFailedStart).
	os.Remove(bin + ".bak")
	os.Remove(bin + ".failed")
	dir := filepath.Dir(bin)
	removeUpgradeLeftovers(dir)
	// What the service created there while it could modify the directory
	// (an earlier upgrade's binary) is its own, and inherits CREATOR OWNER's
	// full control for its owner. Administrators take the ownership over
	// first, so that the icacls below recomputes the inherited entries for
	// them. The service is stopped: nothing adds entries meanwhile.
	if manager != "" {
		if err := giveToAdministrators(dir, true); err != nil {
			return err
		}
	}
	for _, args := range programDirACL(dir, manager != "") {
		if err := setACL(args[0], args[1:]...); err != nil {
			return err
		}
	}
	if err := installtype.WriteMarker(bin, manager); err != nil {
		return fmt.Errorf("record the package manager next to %s: %w", bin, err)
	}
	return nil
}

// removeUpgradeLeftovers deletes the temporary files an interrupted
// self-upgrade left in dir (upgrade.go: .ovp-agent-upgrade-*). Only regular
// files directly in dir go, by Lstat: a link, junction or directory under
// that name stays, and nothing is descended into. Failures are ignored, as
// for the backup files.
func removeUpgradeLeftovers(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".ovp-agent-upgrade-") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
			os.Remove(p)
		}
	}
}

// validateInstall runs every check that only reads, so that a refused
// reinstall leaves the running service alone. secureStateDir and writeConfig
// check the owners again once the directories exist.
func validateInstall(cfg *config.Config, binDir, systemRoot string) error {
	if err := checkWindowsPaths(cfg.Path, cfg.StateDir, binDir, systemRoot); err != nil {
		return err
	}
	if err := checkDedicated(cfg.StateDir, cfg.Path); err != nil {
		return err
	}
	if err := checkOwners(cfg.StateDir, fileOwner); err != nil {
		return err
	}
	return checkOwners(filepath.Dir(cfg.Path), fileOwner)
}

func installWindowsService(cfg *config.Config, exe string) (string, error) {
	bin := windowsBinaryPath(os.Getenv("ProgramFiles"))
	if err := validateInstall(cfg, filepath.Dir(bin), os.Getenv("SystemRoot")); err != nil {
		return "", err
	}

	m, err := connectSCM()
	if err != nil {
		return "", fmt.Errorf("connect to the service manager (run from an elevated prompt): %w", err)
	}
	defer m.Disconnect()

	// An existing service is stopped first so that its binary can be replaced.
	s, openErr := m.OpenService(serviceName)
	if openErr == nil {
		defer s.Close()
		if err := stopService(s, clock.Real()); err != nil {
			return "", err
		}
	}

	if err := placeServiceBinary(exe, bin); err != nil {
		return "", err
	}

	// The service account must write the state directory and read the
	// configuration; nobody else may read either (they hold tokens).
	if err := secureStateDir(cfg.StateDir); err != nil {
		return "", err
	}
	if err := writeConfig(cfg); err != nil {
		return "", err
	}

	args := []string{"run", "--config", cfg.Path}
	display := meta.Name + " Agent"
	description := "Collects host metrics and reports them to the " + meta.Name + " hub."

	if openErr == nil {
		// Reinstall: point the service at the installed binary and the
		// current configuration, and move an earlier LocalService install
		// to the virtual account.
		c, err := s.Config()
		if err != nil {
			return "", err
		}
		c.BinaryPathName = windows.ComposeCommandLine(append([]string{bin}, args...))
		c.StartType = mgr.StartAutomatic
		c.DisplayName, c.Description = display, description
		if err := s.UpdateConfig(withServiceAccount(c)); err != nil {
			return "", fmt.Errorf("update the service: %w", err)
		}
	} else {
		s, err = m.CreateService(serviceName, bin, withServiceAccount(mgr.Config{
			StartType:   mgr.StartAutomatic,
			DisplayName: display,
			Description: description,
		}), args...)
		if err != nil {
			return "", fmt.Errorf("create the service: %w", err)
		}
		defer s.Close()
	}

	// Restart after every failure. The self-upgrade exits with code 10 and a
	// rollback with code 11; both rely on this.
	restart := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: restartDelay}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{restart, restart, restart}, failureReset); err != nil {
		return "", fmt.Errorf("set the recovery actions: %w", err)
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return "", fmt.Errorf("set the recovery actions: %w", err)
	}
	if err := s.Start(); err != nil {
		return "", fmt.Errorf("start the service: %w", err)
	}
	return fmt.Sprintf("ovp-agent is installed and started as the %s service; configuration: %s", serviceName, cfg.Path), nil
}

func uninstallWindowsService() (string, error) {
	m, err := connectSCM()
	if err != nil {
		return "", fmt.Errorf("connect to the service manager (run from an elevated prompt): %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return "", fmt.Errorf("the %s service is not installed: %w", serviceName, err)
	}
	defer s.Close()
	if err := stopService(s, clock.Real()); err != nil {
		return "", err
	}
	if err := s.Delete(); err != nil {
		return "", fmt.Errorf("delete the service: %w", err)
	}

	// Remove the installed binary and upgrade leftovers. When uninstall is
	// run from that very file Windows refuses to delete it; say so.
	bin := windowsBinaryPath(os.Getenv("ProgramFiles"))
	os.Remove(bin + ".bak")
	os.Remove(bin + ".failed")
	os.Remove(bin + installtype.MarkerSuffix)
	note := "the " + serviceName + " service was removed; the configuration file and the state directory were kept"
	if err := os.Remove(bin); err != nil && !errors.Is(err, os.ErrNotExist) {
		return note + "; delete " + bin + " by hand (it is in use)", nil
	}
	// Both directories go only when empty.
	os.Remove(filepath.Dir(bin))
	os.Remove(filepath.Dir(filepath.Dir(bin)))
	return note, nil
}

// stopService asks a running service to stop and waits until it has.
func stopService(s *mgr.Service, clk clock.Clock) error {
	st, err := s.Control(svc.Stop)
	if err != nil {
		// Control fails when the service is not running; Query tells.
		if st, err = s.Query(); err != nil {
			return fmt.Errorf("query the service: %w", err)
		}
	}
	deadline := clk.Now().Add(stopTimeout)
	for st.State != svc.Stopped {
		if clk.Now().After(deadline) {
			return errors.New("the running service did not stop within 30 seconds")
		}
		<-clk.After(stopPoll)
		if st, err = s.Query(); err != nil {
			return fmt.Errorf("query the service: %w", err)
		}
	}
	return nil
}

func icacls(path string, args ...string) error {
	cmd := exec.Command("icacls", append([]string{path}, args...)...)
	cmd.Env = childenv.Scrub(os.Environ()) // no OVP_* tokens for the child
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls %s: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// psQuote returns s as a PowerShell single-quoted string. PowerShell ends
// such a string at ' and also at the typographic single quotes U+2018 to
// U+201B, so each of them is doubled.
func psQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		if r == '\'' || r >= 0x2018 && r <= 0x201B {
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}
