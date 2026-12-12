// Package upgradehelper is the privileged half of pushed upgrades on systemd
// installs, where /opt/ovp-agent belongs to root (plan p2-07, D34). It is
// Linux only; on other systems the package is empty and nothing links it.
//
// The agent runs as the ovp-agent service user and cannot replace its own
// binary. To upgrade, it stages the new binary, the release's SHA256SUMS and
// SHA256SUMS.sig in the spool <state_dir>/upgrade and then writes a request.
// The ovp-agent-upgrade.path unit sees the request and starts
// ovp-agent-upgrade.service, which runs the installed, root-owned binary as
// "ovp-agent upgrade-helper". The helper treats the service user as
// compromised:
//
//   - It opens the spool through the state directory as an os.Root and then
//     checks the opened directory: a directory, owned by the service user,
//     mode 0700. A symlink at any point the service user controls is refused.
//   - Every file in the spool is checked with Lstat inside that root (a
//     regular file, one link), opened without following links or blocking,
//     compared with the Lstat result (os.SameFile) and read within a limit.
//   - "apply" installs only a binary whose SHA-256 is listed, under the agent
//     file name for the requested version and this platform, in a SHA256SUMS
//     whose signature verifies with the embedded release key, and only a
//     version newer than the installed one. The bytes are copied into a new
//     root-owned file in /opt/ovp-agent and hashed while they are copied, so
//     what is checked is what is installed. A build with the placeholder key
//     refuses every apply; there is no override.
//   - "confirm" and "rollback" only delete or restore the backup that the
//     helper's own Replace made in the root-owned install directory. They
//     take no version or path.
//   - The request is removed before anything else, so that a bad request
//     cannot make the path unit fire again, and every request that could be
//     read gets a result.
//
// Known limit: confirm and rollback need no signature. While an upgrade awaits
// confirmation, the service user (or a hub that withholds Welcome) can roll
// the agent back to the previous version that root installed. It cannot pick
// any other file or version.
package upgradehelper
