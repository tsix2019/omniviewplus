// Command openwrthash rewrites PKG_VERSION, PKG_RELEASE and the
// per-architecture source hashes of the omniviewplus-agent OpenWrt package
// from a release's SHA256SUMS. packaging/openwrt/update-hashes.sh verifies
// the signature of SHA256SUMS before it calls this command.
//
//	openwrthash -makefile packaging/openwrt/omniviewplus-agent/Makefile -sums SHA256SUMS -version 0.5.0
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// arches are the release architectures the OpenWrt package maps OpenWrt's
// ARCH to (phase 3 spec 3.1). Every one uses the full agent archive
// ovp-agent_<version>_linux_<arch>.tar.gz: there are no lite assets.
var arches = []string{"amd64", "arm64", "armv7", "mipsle", "mips", "riscv64", "386"}

// archive is the release archive name of arch.
func archive(version, arch string) string {
	return "ovp-agent_" + version + "_linux_" + arch + ".tar.gz"
}

var (
	// apk-tools 3 only accepts plain X.Y.Z versions (shown as X.Y.Z-rN).
	versionRE    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	sumLineRE    = regexp.MustCompile(`^([0-9a-fA-F]{64})\s+\*?(\S+)$`)
	pkgVersionRE = regexp.MustCompile(`(?m)^PKG_VERSION:=(.*)$`)
	pkgReleaseRE = regexp.MustCompile(`(?m)^PKG_RELEASE:=.*$`)
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("openwrthash", flag.ContinueOnError)
	fs.SetOutput(stderr)
	makefile := fs.String("makefile", "packaging/openwrt/omniviewplus-agent/Makefile", "package Makefile to rewrite")
	sumsPath := fs.String("sums", "", "SHA256SUMS of the release, already verified")
	version := fs.String("version", "", "release version, e.g. 0.5.0")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *sumsPath == "" || *version == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: openwrthash [-makefile FILE] -sums FILE -version X.Y.Z")
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "openwrthash:", err)
		return 1
	}
	data, err := os.ReadFile(*sumsPath)
	if err != nil {
		return fail(err)
	}
	sums, err := parseSums(data)
	if err != nil {
		return fail(err)
	}
	mk, err := os.ReadFile(*makefile)
	if err != nil {
		return fail(err)
	}
	v := strings.TrimPrefix(*version, "v")
	out, err := rewrite(mk, v, sums)
	if err != nil {
		return fail(err)
	}
	if err := replaceFile(*makefile, out); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "openwrthash: %s now packages release %s\n", *makefile, v)
	return 0
}

// parseSums reads "<sha256>  <file>" lines (a "*" before the name is
// allowed). A file listed twice with different hashes is an error.
func parseSums(b []byte) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		m := sumLineRE.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("SHA256SUMS line %d is malformed: %q", n, line)
		}
		h := strings.ToLower(m[1])
		if old, ok := out[m[2]]; ok && old != h {
			return nil, fmt.Errorf("SHA256SUMS lists %s twice with different hashes", m[2])
		}
		out[m[2]] = h
	}
	return out, sc.Err()
}

// rewrite returns the Makefile for version with the hashes from sums. It
// fails without partial output when anything expected is missing.
func rewrite(mk []byte, version string, sums map[string]string) ([]byte, error) {
	if !versionRE.MatchString(version) {
		return nil, fmt.Errorf("version %q: OpenWrt packages are only built for final X.Y.Z releases", version)
	}
	versions := pkgVersionRE.FindAllSubmatch(mk, -1)
	if len(versions) != 1 {
		return nil, errors.New("the Makefile must contain exactly one PKG_VERSION:= line")
	}
	if n := len(pkgReleaseRE.FindAll(mk, -1)); n != 1 {
		return nil, errors.New("the Makefile must contain exactly one PKG_RELEASE:= line")
	}
	out := pkgVersionRE.ReplaceAllLiteral(mk, []byte("PKG_VERSION:="+version))
	if strings.TrimSpace(string(versions[0][1])) != version {
		out = pkgReleaseRE.ReplaceAllLiteral(out, []byte("PKG_RELEASE:=1"))
	}
	for _, arch := range arches {
		name := archive(version, arch)
		h, ok := sums[name]
		if !ok {
			return nil, fmt.Errorf("SHA256SUMS has no %s", name)
		}
		re := regexp.MustCompile(`(?m)^OVP_HASH_` + regexp.QuoteMeta(arch) + `:=.*$`)
		if n := len(re.FindAll(out, -1)); n != 1 {
			return nil, fmt.Errorf("the Makefile has %d OVP_HASH_%s lines, want 1", n, arch)
		}
		out = re.ReplaceAllLiteral(out, []byte("OVP_HASH_"+arch+":="+h))
	}
	return out, nil
}

// replaceFile writes data to a temporary file next to path and renames it
// over path, so an interrupted run never leaves a cut Makefile. The file
// keeps the mode of the one it replaces.
func replaceFile(path string, data []byte) (err error) {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Chmod(mode); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
