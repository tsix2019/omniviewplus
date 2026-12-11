// Command bundleagent collects cross-compiled agent binaries under the file
// names the hub serves from /dl/. GoReleaser runs it as a build hook so that
// the hub archive and the hub image can ship every agent.
//
//	bundleagent clean -out DIR
//	bundleagent add -path BIN -target GORELEASER_TARGET -version VERSION -out DIR
//
// Only agent files are ever written or removed in DIR, and symlinks inside it
// are never followed: clean refuses a directory holding anything else, so it
// cannot empty a directory it was pointed at by mistake.
package main

import (
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

// tmpPrefix starts the names of files being written. Such names never pass
// ghrelease.ParseAgentFileName, and clean removes leftovers of an interrupted add.
const tmpPrefix = ".tmp-"

// copyContents copies the binary; a variable only so tests can make it fail.
var copyContents = io.Copy

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// parseTarget turns a GoReleaser build target such as "linux_arm_7" or
// "linux_mipsle_softfloat" into the OS and release arch name.
func parseTarget(target string) (goos, arch string, err error) {
	parts := strings.Split(target, "_")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("malformed target %q", target)
	}
	goos, arch = parts[0], parts[1]
	if arch == "arm" {
		if len(parts) < 3 || !strings.HasPrefix(parts[2], "7") {
			return "", "", fmt.Errorf("target %q: only ARMv7 is supported", target)
		}
		arch = "armv7"
	}
	return goos, arch, nil
}

func run(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: bundleagent clean|add [flags]")
		return 2
	}
	fs := flag.NewFlagSet("bundleagent "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "build/agents", "output directory")
	path := fs.String("path", "", "agent binary to add")
	target := fs.String("target", "", "GoReleaser build target, e.g. linux_arm_7")
	version := fs.String("version", "", "release version without a v prefix")
	fail := func(err error) int {
		fmt.Fprintln(stderr, "bundleagent:", err)
		return 1
	}
	parse := func() bool {
		if err := fs.Parse(args[1:]); err != nil {
			return false
		}
		if fs.NArg() != 0 {
			fmt.Fprintf(stderr, "bundleagent %s: unexpected arguments %q\n", args[0], fs.Args())
			return false
		}
		return true
	}
	switch args[0] {
	case "clean":
		if !parse() {
			return 2
		}
		if err := clean(*out); err != nil {
			return fail(err)
		}
		return 0
	case "add":
		if !parse() {
			return 2
		}
		if *path == "" {
			fmt.Fprintln(stderr, "bundleagent add: -path is required")
			return 2
		}
		goos, arch, err := parseTarget(*target)
		if err != nil {
			return fail(err)
		}
		name := ghrelease.AgentFileName(*version, goos, arch)
		if _, _, _, ok := ghrelease.ParseAgentFileName(name); !ok {
			return fail(fmt.Errorf("%q is not a file name the hub would serve (target %s, version %s)", name, *target, *version))
		}
		if err := add(*out, name, *path); err != nil {
			return fail(err)
		}
		return 0
	default:
		fmt.Fprintf(stderr, "bundleagent: unknown command %q\n", args[0])
		return 2
	}
}

// openOut creates dir if needed and opens it as a root, so that no operation
// can leave it. dir itself must be a real directory, not a symlink.
func openOut(dir string) (*os.Root, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a directory (symlinks are not followed)", dir)
	}
	return os.OpenRoot(dir)
}

// clean removes every agent file (and every leftover temporary file) from
// dir. If dir holds anything else, it fails before removing anything.
func clean(dir string) error {
	root, err := openOut(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	d.Close()
	if err != nil {
		return err
	}
	var remove, foreign []string
	for _, e := range entries {
		name := e.Name()
		_, _, _, isAgent := ghrelease.ParseAgentFileName(name)
		if !e.IsDir() && (isAgent || strings.HasPrefix(name, tmpPrefix)) {
			remove = append(remove, name)
		} else {
			foreign = append(foreign, name)
		}
	}
	if len(foreign) > 0 {
		return fmt.Errorf("%s holds entries that are not agent files, remove them by hand: %s", dir, strings.Join(foreign, ", "))
	}
	for _, name := range remove {
		// Remove never follows a symlink: it removes the link itself.
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	syncDir(root)
	return nil
}

// add durably copies the regular file src into dir under name, mode 0755: a fresh
// temporary file is created exclusively, filled, synced and renamed over
// name, which replaces any existing file or symlink without following it.
func add(dir, name, src string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if fi, err := in.Stat(); err != nil {
		return err
	} else if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", src)
	}
	root, err := openOut(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := tmpPrefix + rand.Text()
	out, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			root.Remove(tmp)
		}
	}()
	_, err = copyContents(out, in)
	if err == nil {
		// Set the mode explicitly so it does not depend on the umask. This is
		// done on the open file, which becomes the final file by rename.
		err = out.Chmod(0o755)
	}
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = root.Rename(tmp, name); err != nil {
		return err
	}
	syncDir(root)
	return nil
}

// syncDir flushes the entries of the directory r is rooted at. Errors are
// ignored because not every platform or filesystem supports it (Windows does
// not), as in hub/update and updatecmd.
func syncDir(r *os.Root) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := r.Open("."); err == nil {
		d.Sync()
		d.Close()
	}
}
