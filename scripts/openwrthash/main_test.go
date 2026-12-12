package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const sampleMakefile = `include $(TOPDIR)/rules.mk

PKG_NAME:=omniviewplus-agent
PKG_VERSION:=0.4.0
PKG_RELEASE:=3

# ovp-hashes-begin (rewritten by scripts/openwrthash; do not edit by hand)
OVP_HASH_amd64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_arm64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_armv7:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mipsle:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mips:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_riscv64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_386:=0000000000000000000000000000000000000000000000000000000000000000
# ovp-hashes-end
`

// releaseSums returns a hash per expected archive plus unrelated files.
func releaseSums(version string) map[string]string {
	out := map[string]string{
		"ovp-hub_" + version + "_linux_amd64.tar.gz":  strings.Repeat("e", 64),
		"ovp-agent_" + version + "_windows_amd64.zip": strings.Repeat("f", 64),
		"ovp-agent_" + version + "_linux_mips":        strings.Repeat("d", 64), // raw agent, not the archive
	}
	for i, arch := range arches {
		out[archive(version, arch)] = fmt.Sprintf("%064x", i+1)
	}
	return out
}

func TestRewriteNewVersion(t *testing.T) {
	sums := releaseSums("0.5.0")
	out, err := rewrite([]byte(sampleMakefile), "0.5.0", sums)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"PKG_VERSION:=0.5.0\n", "PKG_RELEASE:=1\n", "PKG_NAME:=omniviewplus-agent\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, arch := range arches {
		want := fmt.Sprintf("OVP_HASH_%s:=%s\n", arch, sums["ovp-agent_0.5.0_linux_"+arch+".tar.gz"])
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(s, strings.Repeat("0", 64)) {
		t.Error("an all-zero hash is left")
	}
}

func TestRewriteSameVersionKeepsRelease(t *testing.T) {
	out, err := rewrite([]byte(sampleMakefile), "0.4.0", releaseSums("0.4.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("PKG_RELEASE:=3\n")) {
		t.Error("PKG_RELEASE must be kept when the version does not change")
	}
}

func TestRewriteErrors(t *testing.T) {
	if _, err := rewrite([]byte(sampleMakefile), "0.5.0-rc.1", releaseSums("0.5.0-rc.1")); err == nil {
		t.Error("a pre-release version must be rejected")
	}
	missing := releaseSums("0.5.0")
	delete(missing, "ovp-agent_0.5.0_linux_mips.tar.gz")
	if _, err := rewrite([]byte(sampleMakefile), "0.5.0", missing); err == nil || !strings.Contains(err.Error(), "linux_mips.tar.gz") {
		t.Errorf("err = %v, want the missing archive named", err)
	}
	noLine := strings.Replace(sampleMakefile, "OVP_HASH_riscv64:=", "# OVP_HASH_riscv64:=", 1)
	if _, err := rewrite([]byte(noLine), "0.5.0", releaseSums("0.5.0")); err == nil {
		t.Error("a missing hash line must be rejected")
	}
	twoHashes := sampleMakefile + "OVP_HASH_mips:=" + strings.Repeat("0", 64) + "\n"
	if _, err := rewrite([]byte(twoHashes), "0.5.0", releaseSums("0.5.0")); err == nil {
		t.Error("two OVP_HASH_mips lines must be rejected")
	}
	twoVersions := sampleMakefile + "PKG_VERSION:=9.9.9\n"
	if _, err := rewrite([]byte(twoVersions), "0.5.0", releaseSums("0.5.0")); err == nil {
		t.Error("two PKG_VERSION lines must be rejected")
	}
	noRelease := strings.Replace(sampleMakefile, "PKG_RELEASE:=3\n", "", 1)
	if _, err := rewrite([]byte(noRelease), "0.5.0", releaseSums("0.5.0")); err == nil {
		t.Error("a missing PKG_RELEASE line must be rejected")
	}
}

func TestParseSums(t *testing.T) {
	h1, h2 := strings.Repeat("a", 64), strings.Repeat("B", 64)
	got, err := parseSums([]byte(h1 + "  ovp-agent_0.5.0_linux_amd64.tar.gz\n\n" + h2 + " *ovp-agent_0.5.0_linux_mips.tar.gz\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got["ovp-agent_0.5.0_linux_amd64.tar.gz"] != h1 || got["ovp-agent_0.5.0_linux_mips.tar.gz"] != strings.ToLower(h2) {
		t.Errorf("parseSums = %v", got)
	}
	if _, err := parseSums([]byte("not-a-hash  file\n")); err == nil {
		t.Error("a malformed line must be rejected")
	}
	dup := h1 + "  ovp-agent_0.5.0_linux_amd64.tar.gz\n" + strings.Repeat("c", 64) + "  ovp-agent_0.5.0_linux_amd64.tar.gz\n"
	if _, err := parseSums([]byte(dup)); err == nil {
		t.Error("two different hashes for one file must be rejected")
	}
}

// The real package Makefile must agree with the table above.
func TestPackageMakefileMatchesArches(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "packaging", "openwrt", "omniviewplus-agent", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range regexp.MustCompile(`(?m)^\s+OVP_ARCH:=(\S+)$`).FindAllSubmatch(b, -1) {
		got = append(got, string(m[1]))
	}
	want := slices.Clone(arches)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("Makefile maps to %v, want %v", got, want)
	}
	for _, arch := range arches {
		if !regexp.MustCompile(`(?m)^OVP_HASH_` + regexp.QuoteMeta(arch) + `:=[0-9a-f]{64}$`).Match(b) {
			t.Errorf("Makefile has no OVP_HASH_%s line", arch)
		}
	}
	if !bytes.Contains(b, []byte("PKG_SOURCE:=ovp-agent_$(PKG_VERSION)_linux_$(OVP_ARCH).tar.gz")) {
		t.Error("PKG_SOURCE does not follow the release archive names")
	}
	// P3-s: the armv7 binary needs an FPU and the 386 one SSE2, so those
	// two architectures are allowed only together with their guard.
	// depends_test.sh checks the effect in the SDKs, which needs a network.
	dep := regexp.MustCompile(`(?m)^\s*DEPENDS:=@\(([^\n]*)\)\s+\+ca-bundle$`).FindSubmatch(b)
	if dep == nil {
		t.Fatal("Makefile has no DEPENDS:=@(...) +ca-bundle line")
	}
	terms := strings.Split(string(dep[1]), "||")
	for _, want := range []string{"(arm_v7&&HAS_FPU)", "(i386&&TARGET_x86_generic)"} {
		if !slices.Contains(terms, want) {
			t.Errorf("DEPENDS terms %q lack %s", terms, want)
		}
	}
	for _, bare := range []string{"arm_v7", "i386", "arm"} {
		if slices.Contains(terms, bare) {
			t.Errorf("DEPENDS allows %s without its guard: %q", bare, terms)
		}
	}
	// update-hashes.sh must be able to rewrite the committed Makefile.
	if _, err := rewrite(b, "0.5.0", releaseSums("0.5.0")); err != nil {
		t.Errorf("the package Makefile cannot be rewritten: %v", err)
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	mk := filepath.Join(dir, "Makefile")
	sumsFile := filepath.Join(dir, "SHA256SUMS")
	if err := os.WriteFile(mk, []byte(sampleMakefile), 0o644); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for name, h := range releaseSums("0.5.0") {
		lines = append(lines, h+"  "+name)
	}
	if err := os.WriteFile(sumsFile, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-makefile", mk, "-sums", sumsFile, "-version", "v0.5.0"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	b, err := os.ReadFile(mk)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("PKG_VERSION:=0.5.0\n")) {
		t.Errorf("Makefile not rewritten:\n%s", b)
	}
	if !strings.Contains(stdout.String(), "now packages release 0.5.0") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if code := run([]string{"-makefile", mk}, &stdout, &stderr); code != 2 {
		t.Errorf("missing flags: exit %d, want 2", code)
	}
	if code := run([]string{"-makefile", mk, "-sums", sumsFile, "-version", "0.5.0", "extra"}, &stdout, &stderr); code != 2 {
		t.Errorf("extra argument: exit %d, want 2", code)
	}
	before, err := os.ReadFile(mk)
	if err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"-makefile", mk, "-sums", sumsFile, "-version", "0.6.0"}, &stdout, &stderr); code != 1 {
		t.Errorf("unknown release: exit %d, want 1", code)
	}
	after, err := os.ReadFile(mk)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("a failed run must leave the Makefile unchanged")
	}
}

// run replaces the Makefile through a temporary file in the same directory
// and leaves nothing else behind.
// TestRunWritesAtomically checks that run replaces the Makefile with a new
// file renamed into place, the only way an interrupted run cannot leave a
// cut Makefile: a hard link to the old file must keep the old content, and
// the path must name another file afterwards. Writing in place, as
// os.WriteFile does, fails both checks.
func TestRunWritesAtomically(t *testing.T) {
	dir := t.TempDir()
	mk := filepath.Join(dir, "Makefile")
	sumsFile := filepath.Join(dir, "SHA256SUMS")
	if err := os.WriteFile(mk, []byte(sampleMakefile), 0o644); err != nil {
		t.Fatal(err)
	}
	oldLink := filepath.Join(t.TempDir(), "old-makefile")
	if err := os.Link(mk, oldLink); err != nil {
		t.Skipf("hard links are not supported here: %v", err)
	}
	before, err := os.Stat(mk)
	if err != nil {
		t.Fatal(err)
	}
	// On Windows the file ID of a FileInfo from os.Stat is read on the
	// first SameFile call, from the path: read it now, before the rewrite.
	os.SameFile(before, before)
	var lines []string
	for name, h := range releaseSums("0.5.0") {
		lines = append(lines, h+"  "+name)
	}
	if err := os.WriteFile(sumsFile, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-makefile", mk, "-sums", sumsFile, "-version", "0.5.0"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"Makefile", "SHA256SUMS"}) {
		t.Errorf("directory holds %v, want only Makefile and SHA256SUMS", names)
	}
	fi, err := os.Stat(mk)
	if err != nil || fi.Mode().Perm()&0o444 != 0o444 {
		t.Fatalf("Makefile mode after the rewrite: %v, %v", fi, err)
	}
	if os.SameFile(before, fi) {
		t.Error("the Makefile was rewritten in place, not replaced by a rename")
	}
	if old, err := os.ReadFile(oldLink); err != nil || string(old) != sampleMakefile {
		t.Errorf("the old Makefile changed while the new one was written (err %v)", err)
	}
	if b, err := os.ReadFile(mk); err != nil || !strings.Contains(string(b), "PKG_VERSION:=0.5.0") {
		t.Errorf("the Makefile was not rewritten (err %v)", err)
	}
}
