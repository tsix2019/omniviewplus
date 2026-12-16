package ghrelease_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"errors"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

func TestNames(t *testing.T) {
	for goarch, want := range map[string]string{"arm": "armv7", "amd64": "amd64", "mipsle": "mipsle", "386": "386"} {
		if got := ghrelease.ArchName(goarch); got != want {
			t.Errorf("ArchName(%q) = %q, want %q", goarch, got, want)
		}
	}
	if got := ghrelease.BinaryName("ovp-agent", "windows"); got != "ovp-agent.exe" {
		t.Errorf("BinaryName windows = %q", got)
	}
	if got := ghrelease.BinaryName("ovp-agent", "linux"); got != "ovp-agent" {
		t.Errorf("BinaryName linux = %q", got)
	}
	if got := ghrelease.ArchiveName("ovp-agent", "0.2.0", "linux", "armv7"); got != "ovp-agent_0.2.0_linux_armv7.tar.gz" {
		t.Errorf("ArchiveName linux = %q", got)
	}
	if got := ghrelease.ArchiveName("ovp-hub", "0.2.0", "windows", "amd64"); got != "ovp-hub_0.2.0_windows_amd64.zip" {
		t.Errorf("ArchiveName windows = %q", got)
	}
}

func TestExtractTarGzAndZip(t *testing.T) {
	files := map[string][]byte{
		"ovp-hub":                           []byte("hub"),
		"agents/ovp-agent_0.2.0_linux_mips": []byte("agent"),
	}
	for name, data := range map[string][]byte{"a.tar.gz": ghtest.TarGz(files), "a.zip": ghtest.Zip(files)} {
		dir := t.TempDir()
		archive := filepath.Join(dir, name)
		os.WriteFile(archive, data, 0o644)
		out := filepath.Join(dir, "out")
		got, err := ghrelease.Extract(archive, out)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sort.Strings(got)
		if len(got) != 2 || got[0] != "agents/ovp-agent_0.2.0_linux_mips" || got[1] != "ovp-hub" {
			t.Errorf("%s: extracted %v", name, got)
		}
		b, err := os.ReadFile(filepath.Join(out, "agents", "ovp-agent_0.2.0_linux_mips"))
		if err != nil || string(b) != "agent" {
			t.Errorf("%s: nested file = %q, %v", name, b, err)
		}
	}
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
	tw.Write([]byte("x"))
	tw.Close()
	gz.Close()

	dir := t.TempDir()
	archive := filepath.Join(dir, "evil.tar.gz")
	os.WriteFile(archive, buf.Bytes(), 0o644)
	if _, err := ghrelease.Extract(archive, filepath.Join(dir, "out")); err == nil {
		t.Fatal("expected an error for an entry escaping the destination")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); !os.IsNotExist(err) {
		t.Fatal("file was written outside the destination directory")
	}
}

// ExtractZip and ExtractTarGz handle one format each, so that a binary can
// link only the format its own release uses; the other one is refused by
// name before the file is read.
func TestExtractSingleFormat(t *testing.T) {
	files := map[string][]byte{"ovp-agent": []byte("agent")}
	dir := t.TempDir()
	tgz := filepath.Join(dir, "a.tar.gz")
	zp := filepath.Join(dir, "a.zip")
	os.WriteFile(tgz, ghtest.TarGz(files), 0o644)
	os.WriteFile(zp, ghtest.Zip(files), 0o644)

	for _, tc := range []struct {
		name    string
		extract func(string, string) ([]string, error)
		ok, bad string
	}{
		{"ExtractTarGz", ghrelease.ExtractTarGz, tgz, zp},
		{"ExtractZip", ghrelease.ExtractZip, zp, tgz},
	} {
		out := filepath.Join(dir, tc.name)
		got, err := tc.extract(tc.ok, out)
		if err != nil || len(got) != 1 || got[0] != "ovp-agent" {
			t.Errorf("%s(%s) = %v, %v", tc.name, filepath.Base(tc.ok), got, err)
		}
		if b, err := os.ReadFile(filepath.Join(out, "ovp-agent")); err != nil || string(b) != "agent" {
			t.Errorf("%s: file = %q, %v", tc.name, b, err)
		}
		other := filepath.Join(dir, tc.name+"-other")
		if _, err := tc.extract(tc.bad, other); err == nil || !strings.Contains(err.Error(), "unsupported archive format") {
			t.Errorf("%s(%s) error = %v, want unsupported archive format", tc.name, filepath.Base(tc.bad), err)
		}
		if _, err := os.Stat(other); !os.IsNotExist(err) {
			t.Errorf("%s created %s for a refused archive", tc.name, other)
		}
	}
}

func TestExtractUnknownFormat(t *testing.T) {
	if _, err := ghrelease.Extract("thing.rar", t.TempDir()); err == nil {
		t.Fatal("expected an error for an unsupported archive format")
	}
}

// Hardening tests. Archives are built by hand so they can contain entries
// that the ghtest helpers never produce.

type tarEntry struct {
	name string
	typ  byte // tar.TypeReg when zero
	mode int64
	link string
	data string
}

func buildTarGz(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: e.mode, Linkname: e.link}
		if e.typ == tar.TypeXGlobalHeader {
			hdr = &tar.Header{Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": "global"}}
		}
		if hdr.Typeflag == 0 {
			hdr.Typeflag = tar.TypeReg
		}
		if hdr.Mode == 0 && hdr.Typeflag != tar.TypeXGlobalHeader {
			hdr.Mode = 0o644
		}
		if hdr.Typeflag == tar.TypeReg {
			hdr.Size = int64(len(e.data))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %q: %v", e.name, err)
		}
		if _, err := tw.Write([]byte(e.data)); err != nil {
			t.Fatalf("tar data %q: %v", e.name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type zipEntry struct {
	name string
	mode fs.FileMode // left unset when zero
	data string
}

func buildZip(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		fh := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			fh.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatalf("zip header %q: %v", e.name, err)
		}
		if e.data != "" {
			if _, err := w.Write([]byte(e.data)); err != nil {
				t.Fatalf("zip data %q: %v", e.name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// writeArchive stores data as name in a fresh directory and returns the
// archive path and a not yet existing destination directory next to it.
func writeArchive(t *testing.T, name string, data []byte) (archive, out string) {
	t.Helper()
	dir := t.TempDir()
	archive = filepath.Join(dir, name)
	if err := os.WriteFile(archive, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return archive, filepath.Join(dir, "out")
}

// assertRejected runs Extract, expects an error and checks that nothing was
// left behind: the destination Extract created is gone again and nothing
// besides the archive exists next to it.
func assertRejected(t *testing.T, label, archive, out string) {
	t.Helper()
	names, err := ghrelease.Extract(archive, out)
	if err == nil {
		t.Errorf("%s: Extract succeeded with %v, want an error", label, names)
		return
	}
	if names != nil {
		t.Errorf("%s: names = %v on error, want nil", label, names)
	}
	if _, statErr := os.Lstat(out); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("%s: destination left behind after error %v", label, err)
	}
	ents, _ := os.ReadDir(filepath.Dir(archive))
	if len(ents) != 1 {
		var got []string
		for _, e := range ents {
			got = append(got, e.Name())
		}
		t.Errorf("%s: files next to the archive: %v", label, got)
	}
}

func TestExtractRejectsUnsafePaths(t *testing.T) {
	bad := []string{
		"../x",
		"a/../../x",
		"a/../x", // stays inside once cleaned, but ".." is never accepted
		"..",
		"/abs",
		`C:\x`,
		"C:x",
		"C:/x",
		`\\server\share\x`,
		`a\b`,
		`..\x`,
		"",
	}
	for _, name := range bad {
		// A valid entry first, so the test also checks that it is removed.
		tgz := buildTarGz(t, tarEntry{name: "ok", data: "ok"}, tarEntry{name: name, data: "evil"})
		archive, out := writeArchive(t, "a.tar.gz", tgz)
		assertRejected(t, "tar "+name, archive, out)

		zp := buildZip(t, zipEntry{name: "ok", data: "ok"}, zipEntry{name: name, data: "evil"})
		archive, out = writeArchive(t, "a.zip", zp)
		assertRejected(t, "zip "+name, archive, out)
	}
	// Names the tar writer refuses to encode: NUL bytes and a bare "/".
	for name, data := range map[string]string{"a\x00b": "evil", "/": ""} {
		zp := buildZip(t, zipEntry{name: "ok", data: "ok"}, zipEntry{name: name, data: data})
		archive, out := writeArchive(t, "a.zip", zp)
		assertRejected(t, "zip "+name, archive, out)
	}
}

func TestExtractRejectsLinksAndSpecialFiles(t *testing.T) {
	tarCases := map[string]tarEntry{
		"relative symlink": {name: "link", typ: tar.TypeSymlink, link: "../outside"},
		"absolute symlink": {name: "link", typ: tar.TypeSymlink, link: "/etc/passwd"},
		"hard link":        {name: "hard", typ: tar.TypeLink, link: "ok"},
		"char device":      {name: "dev", typ: tar.TypeChar},
		"block device":     {name: "dev", typ: tar.TypeBlock},
		"fifo":             {name: "fifo", typ: tar.TypeFifo},
	}
	for label, e := range tarCases {
		archive, out := writeArchive(t, "a.tar.gz", buildTarGz(t, tarEntry{name: "ok", data: "ok"}, e))
		assertRejected(t, "tar "+label, archive, out)
	}
	zipCases := map[string]zipEntry{
		"symlink":     {name: "link", mode: fs.ModeSymlink | 0o777, data: "../outside"},
		"named pipe":  {name: "fifo", mode: fs.ModeNamedPipe | 0o644},
		"device":      {name: "dev", mode: fs.ModeDevice | 0o644},
		"char device": {name: "dev", mode: fs.ModeDevice | fs.ModeCharDevice | 0o644},
	}
	for label, e := range zipCases {
		archive, out := writeArchive(t, "a.zip", buildZip(t, zipEntry{name: "ok", data: "ok"}, e))
		assertRejected(t, "zip "+label, archive, out)
	}
}

func TestExtractEnforcesLimits(t *testing.T) {
	ghrelease.SetExtractLimitsForTesting(t, 100, 60, 3)
	n := func(k int) string { return strings.Repeat("z", k) }

	bad := map[string][][2]string{
		"file over limit":    {{"big", n(61)}},
		"total over limit":   {{"a", n(50)}, {"b", n(51)}},
		"too many entries":   {{"a", "1"}, {"b", "2"}, {"c", "3"}, {"d", "4"}},
		"dirs count as well": {{"a/", ""}, {"b/", ""}, {"c/", ""}, {"d", "4"}},
	}
	for label, files := range bad {
		var te []tarEntry
		var ze []zipEntry
		for _, f := range files {
			if strings.HasSuffix(f[0], "/") {
				te = append(te, tarEntry{name: f[0], typ: tar.TypeDir, mode: 0o755})
			} else {
				te = append(te, tarEntry{name: f[0], data: f[1]})
			}
			ze = append(ze, zipEntry{name: f[0], data: f[1]})
		}
		archive, out := writeArchive(t, "a.tar.gz", buildTarGz(t, te...))
		assertRejected(t, "tar "+label, archive, out)
		archive, out = writeArchive(t, "a.zip", buildZip(t, ze...))
		assertRejected(t, "zip "+label, archive, out)
	}

	// Exactly at the limits is fine.
	ok := map[string][]byte{"a": []byte(n(60)), "b": []byte(n(40))}
	for name, data := range map[string][]byte{"a.tar.gz": ghtest.TarGz(ok), "a.zip": ghtest.Zip(ok)} {
		archive, out := writeArchive(t, name, data)
		if got, err := ghrelease.Extract(archive, out); err != nil || len(got) != 2 {
			t.Errorf("%s at the limits: %v, %v", name, got, err)
		}
	}
}

// A zip entry whose header claims 10 bytes but which inflates to far more
// must not be trusted.
func TestExtractZipWithLyingSize(t *testing.T) {
	ghrelease.SetExtractLimitsForTesting(t, 100, 60, 3)
	payload := bytes.Repeat([]byte{0}, 10_000)
	var raw bytes.Buffer
	fw, _ := flate.NewWriter(&raw, flate.BestCompression)
	fw.Write(payload)
	fw.Close()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateRaw(&zip.FileHeader{
		Name:               "bomb",
		Method:             zip.Deflate,
		CRC32:              crc32.ChecksumIEEE(payload),
		CompressedSize64:   uint64(raw.Len()),
		UncompressedSize64: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(raw.Bytes())
	zw.Close()

	archive, out := writeArchive(t, "a.zip", buf.Bytes())
	assertRejected(t, "zip lying size", archive, out)
}

func TestExtractRejectsDuplicateEntries(t *testing.T) {
	tarCases := map[string][]tarEntry{
		"same file twice":   {{name: "a", data: "1"}, {name: "a", data: "2"}},
		"cleaned duplicate": {{name: "a", data: "1"}, {name: "./a", data: "2"}},
		"file then dir":     {{name: "a", data: "1"}, {name: "a/", typ: tar.TypeDir, mode: 0o755}},
		"dir twice":         {{name: "d/", typ: tar.TypeDir, mode: 0o755}, {name: "d/", typ: tar.TypeDir, mode: 0o755}},
	}
	for label, entries := range tarCases {
		archive, out := writeArchive(t, "a.tar.gz", buildTarGz(t, entries...))
		assertRejected(t, "tar "+label, archive, out)
	}
	zipCases := map[string][]zipEntry{
		"same file twice": {{name: "a", data: "1"}, {name: "a", data: "2"}},
		"file then dir":   {{name: "a", data: "1"}, {name: "a/"}},
	}
	for label, entries := range zipCases {
		archive, out := writeArchive(t, "a.zip", buildZip(t, entries...))
		assertRejected(t, "zip "+label, archive, out)
	}
}

func TestExtractNeverOverwritesExistingFiles(t *testing.T) {
	archive, out := writeArchive(t, "a.tar.gz", ghtest.TarGz(map[string][]byte{"new": []byte("n"), "ovp-hub": []byte("hub")}))
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "ovp-hub"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ghrelease.Extract(archive, out); err == nil {
		t.Fatal("expected an error for an entry that already exists")
	}
	if b, err := os.ReadFile(filepath.Join(out, "ovp-hub")); err != nil || string(b) != "old" {
		t.Errorf("existing file = %q, %v; want it untouched", b, err)
	}
	if _, err := os.Lstat(filepath.Join(out, "new")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("file created by the failed call was not removed: %v", err)
	}
}

func TestExtractDoesNotFollowExistingSymlinks(t *testing.T) {
	outside := t.TempDir()
	archive, out := writeArchive(t, "a.tar.gz", ghtest.TarGz(map[string][]byte{"agents/x": []byte("x")}))
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(out, "agents")); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	if _, err := ghrelease.Extract(archive, out); err == nil {
		t.Fatal("expected an error when a destination directory is a symlink")
	}
	if _, err := os.Lstat(filepath.Join(outside, "x")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("file was written through a symlink: %v", err)
	}
}

func TestExtractDirectoriesAndGlobalHeader(t *testing.T) {
	tgz := buildTarGz(t,
		tarEntry{name: "pax_global_header", typ: tar.TypeXGlobalHeader},
		tarEntry{name: "./", typ: tar.TypeDir, mode: 0o755},
		tarEntry{name: "agents/", typ: tar.TypeDir, mode: 0o755},
		tarEntry{name: "agents/x", data: "x"},
		tarEntry{name: "./ovp-hub", data: "hub"},
		tarEntry{name: "empty/", typ: tar.TypeDir, mode: 0o755},
	)
	zp := buildZip(t, zipEntry{name: "agents/"}, zipEntry{name: "agents/x", data: "x"}, zipEntry{name: "ovp-hub", data: "hub"}, zipEntry{name: "empty/"})
	for name, data := range map[string][]byte{"a.tar.gz": tgz, "a.zip": zp} {
		archive, out := writeArchive(t, name, data)
		got, err := ghrelease.Extract(archive, out)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sort.Strings(got)
		if len(got) != 2 || got[0] != "agents/x" || got[1] != "ovp-hub" {
			t.Errorf("%s: extracted %v", name, got)
		}
		if fi, err := os.Stat(filepath.Join(out, "empty")); err != nil || !fi.IsDir() {
			t.Errorf("%s: empty directory not created: %v", name, err)
		}
	}
}

func TestExtractFileModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not meaningful on Windows")
	}
	const special = fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky
	tgz := buildTarGz(t,
		tarEntry{name: "d/", typ: tar.TypeDir, mode: 0o7777},
		tarEntry{name: "d/suid", mode: 0o7777, data: "x"},
		tarEntry{name: "plain", mode: 0o666, data: "x"},
	)
	zp := buildZip(t,
		zipEntry{name: "d/", mode: fs.ModeDir | special | 0o777},
		zipEntry{name: "d/suid", mode: special | 0o777, data: "x"},
		zipEntry{name: "plain", mode: 0o666, data: "x"},
	)
	for name, data := range map[string][]byte{"a.tar.gz": tgz, "a.zip": zp} {
		archive, out := writeArchive(t, name, data)
		if _, err := ghrelease.Extract(archive, out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for rel, exec := range map[string]bool{"d": true, "d/suid": true, "plain": false} {
			fi, err := os.Lstat(filepath.Join(out, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			m := fi.Mode()
			if m&special != 0 {
				t.Errorf("%s %s: mode %v has setuid/setgid/sticky bits", name, rel, m)
			}
			if m.Perm()&0o022 != 0 {
				t.Errorf("%s %s: mode %v is group or world writable", name, rel, m)
			}
			if (m.Perm()&0o100 != 0) != exec {
				t.Errorf("%s %s: mode %v, want executable = %v", name, rel, m, exec)
			}
		}
	}
}

// The full whitelist is exercised through hub/update.ParseAgentFileName; this
// pins the shared rule here as well.
func TestParseAgentFileName(t *testing.T) {
	v, goos, arch, ok := ghrelease.ParseAgentFileName("ovp-agent_1.0.0-rc.1+b.2_windows_arm64.exe")
	if !ok || v != "1.0.0-rc.1+b.2" || goos != "windows" || arch != "arm64" {
		t.Errorf("parse = %q %q %q %v", v, goos, arch, ok)
	}
	for _, bad := range []string{
		"",
		"SHA256SUMS",
		"ovp-agent",
		"ovp-agent_0.2.0_linux_amd64.exe", // .exe only on windows
		"ovp-agent_0.2.0_windows_amd64",   // windows needs .exe
		"ovp-agent_0.2.0_windows_arm64",
		"ovp-agent_0.2.0_plan9_amd64",
		"ovp-agent_0.2.0_linux_sparc",
		"ovp-agent_0.2.0_linux_arm",        // the release arch name is armv7
		"ovp-agent_0.2.0_windows_mips.exe", // never built
		"ovp-agent_0.2.0_windows_386.exe",
		"ovp-agent_0.2.0_darwin_riscv64",
		"ovp-agent_0.2.0_freebsd_amd64.exe", // .exe only on windows
		"ovp-agent_0.2.0_freebsd_arm64",     // only freebsd/amd64 is built
		"ovp-agent_0.2.0_freebsd_armv7",
		"ovp-agent_0.2.0_netbsd_amd64",
		"ovp-agent_0.2.0_FreeBSD_amd64",
		"ovp-agent_notaversion_linux_amd64",
		"ovp-agent_v0.2.0_linux_amd64", // versions are stored without the "v"
		"ovp-agent_V0.2.0_linux_amd64",
		"ovp-agent_0.2..0_linux_amd64",
		"ovp-agent_0.2_linux_amd64",
		"ovp-agent__linux_amd64",
		"ovp-agent_0.2.0_linux_amd64 ",
		" ovp-agent_0.2.0_linux_amd64",
		"ovp-agent_0.2.0_linux_amd64\n",
		"OVP-AGENT_0.2.0_linux_amd64",
		"ovp-agent_0.2.0_Linux_amd64",
		"ovp-agent_0.2.0_linux_amd64.tar.gz",
		"ovp-agent_0.2.0_windows_amd64.zip",
		"ovp-agent_0.2.0_windows_amd64.EXE",
		"../ovp-agent_0.2.0_linux_amd64",
		"agents/ovp-agent_0.2.0_linux_amd64",
		"agents\\ovp-agent_0.2.0_linux_amd64",
		"ovp-agent_0.2.0_linux_amd64/../../etc/passwd",
		".ovp-agent_0.2.0_linux_amd64",
		".tmp-123",
		".ovp-update-123",
		"ovp-hub_0.2.0_linux_amd64",
	} {
		if _, _, _, ok := ghrelease.ParseAgentFileName(bad); ok {
			t.Errorf("ParseAgentFileName(%q) accepted a bad name", bad)
		}
	}
	if !ghrelease.IsAgentTarget("linux", "armv7") || ghrelease.IsAgentTarget("linux", "arm") || ghrelease.IsAgentTarget("windows", "mips") ||
		!ghrelease.IsAgentTarget("freebsd", "amd64") || ghrelease.IsAgentTarget("freebsd", "arm64") {
		t.Error("IsAgentTarget disagrees with the released targets")
	}
}

func TestAgentFileName(t *testing.T) {
	for _, c := range []struct{ version, goos, arch, want string }{
		{"0.2.0", "linux", "armv7", "ovp-agent_0.2.0_linux_armv7"},
		{"0.2.0", "windows", "amd64", "ovp-agent_0.2.0_windows_amd64.exe"},
		{"1.0.0-rc.1", "darwin", "arm64", "ovp-agent_1.0.0-rc.1_darwin_arm64"},
		{"0.7.0", "freebsd", "amd64", "ovp-agent_0.7.0_freebsd_amd64"},
	} {
		got := ghrelease.AgentFileName(c.version, c.goos, c.arch)
		if got != c.want {
			t.Errorf("AgentFileName(%q, %q, %q) = %q; want %q", c.version, c.goos, c.arch, got, c.want)
		}
		if v, goos, arch, ok := ghrelease.ParseAgentFileName(got); !ok || v != c.version || goos != c.goos || arch != c.arch {
			t.Errorf("ParseAgentFileName(%q) = %q %q %q %v; want the inputs back", got, v, goos, arch, ok)
		}
	}
}
