//go:build !unix

package nas

// qnapOwner is not available here; the tests that use it run on Linux only
// (needShell).
func qnapOwner(string) (uid, gid int, ok bool) { return 0, 0, false }
