package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const testRepo = "tsix2019/omniviewplus"

// bundle writes files into a fresh directory, like the agents/ dir of a release.
func bundle(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func openRepo(t *testing.T, files map[string]string) *Repo {
	t.Helper()
	r, err := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Import(bundle(t, files)); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAgentFileNames(t *testing.T) {
	if got := AgentFileName("0.2.0", "linux", "armv7"); got != "ovp-agent_0.2.0_linux_armv7" {
		t.Errorf("linux name = %q", got)
	}
	if got := AgentFileName("0.2.0", "windows", "amd64"); got != "ovp-agent_0.2.0_windows_amd64.exe" {
		t.Errorf("windows name = %q", got)
	}
	v, goos, arch, ok := ParseAgentFileName("ovp-agent_0.2.0_linux_mipsle")
	if !ok || v != "0.2.0" || goos != "linux" || arch != "mipsle" {
		t.Errorf("parse = %q %q %q %v", v, goos, arch, ok)
	}
	for _, bad := range []string{
		"SHA256SUMS",
		"ovp-agent",
		"ovp-agent_0.2.0_linux_amd64.exe", // .exe only on windows
		"ovp-agent_0.2.0_windows_amd64",   // windows needs .exe
		"ovp-agent_0.2.0_plan9_amd64",
		"ovp-agent_0.2.0_linux_sparc",
		"ovp-agent_notaversion_linux_amd64",
		"../ovp-agent_0.2.0_linux_amd64",
		"ovp-agent_0.2.0_linux_amd64/../../etc/passwd",
		"ovp-hub_0.2.0_linux_amd64",
	} {
		if _, _, _, ok := ParseAgentFileName(bad); ok {
			t.Errorf("ParseAgentFileName(%q) accepted a bad name", bad)
		}
	}
}

func TestImportCopiesHashesAndPersists(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agents")
	r, err := OpenRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	src := bundle(t, map[string]string{
		"ovp-agent_0.2.0_linux_amd64":       "linux-amd64-binary",
		"ovp-agent_0.2.0_windows_amd64.exe": "windows-binary",
		"README.txt":                        "ignored",
	})
	n, err := r.Import(src)
	if err != nil || n != 2 {
		t.Fatalf("Import = %d, %v; want 2 files", n, err)
	}
	if n, _ := r.Import(src); n != 0 {
		t.Errorf("second Import copied %d files, want 0", n)
	}

	f, ok := r.Lookup("0.2.0", "linux", "amd64")
	if !ok {
		t.Fatal("linux/amd64 not found after import")
	}
	sum := sha256.Sum256([]byte("linux-amd64-binary"))
	if f.SHA256 != hex.EncodeToString(sum[:]) || f.Size != int64(len("linux-amd64-binary")) {
		t.Errorf("file = %+v", f)
	}
	if want := filepath.Join(root, "0.2.0", "ovp-agent_0.2.0_linux_amd64"); r.Path(f) != want {
		t.Errorf("Path = %q, want %q", r.Path(f), want)
	}
	if b, _ := os.ReadFile(r.Path(f)); string(b) != "linux-amd64-binary" {
		t.Errorf("stored content = %q", b)
	}

	reopened, err := OpenRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Get("ovp-agent_0.2.0_windows_amd64.exe"); !ok {
		t.Error("files must survive reopening the repository")
	}
}

func TestImportMissingDirIsNotAnError(t *testing.T) {
	r, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if n, err := r.Import(filepath.Join(t.TempDir(), "does-not-exist")); n != 0 || err != nil {
		t.Fatalf("Import = %d, %v", n, err)
	}
}

// A hub that was rolled back after a failed self-update finds the newer
// release's agents next to it; it must not take in agents newer than itself.
func TestImportUpToSkipsNewerVersions(t *testing.T) {
	src := bundle(t, map[string]string{
		"ovp-agent_0.2.0_linux_amd64":       "same",
		"ovp-agent_0.1.0_linux_amd64":       "older",
		"ovp-agent_0.3.0-rc.1_linux_amd64":  "newer pre-release",
		"ovp-agent_0.3.0_linux_amd64":       "newer",
		"ovp-agent_0.3.0_windows_amd64.exe": "newer windows",
	})
	for _, tc := range []struct {
		max  string
		want []string
	}{
		{"0.2.0", []string{"ovp-agent_0.1.0_linux_amd64", "ovp-agent_0.2.0_linux_amd64"}},
		// Development builds and unparsable versions take everything.
		{"dev", []string{"ovp-agent_0.1.0_linux_amd64", "ovp-agent_0.2.0_linux_amd64",
			"ovp-agent_0.3.0-rc.1_linux_amd64", "ovp-agent_0.3.0_linux_amd64", "ovp-agent_0.3.0_windows_amd64.exe"}},
		{"", []string{"ovp-agent_0.1.0_linux_amd64", "ovp-agent_0.2.0_linux_amd64",
			"ovp-agent_0.3.0-rc.1_linux_amd64", "ovp-agent_0.3.0_linux_amd64", "ovp-agent_0.3.0_windows_amd64.exe"}},
	} {
		r, err := OpenRepo(filepath.Join(t.TempDir(), "agents"))
		if err != nil {
			t.Fatal(err)
		}
		n, err := r.ImportUpTo(context.Background(), src, tc.max)
		if err != nil || n != len(tc.want) {
			t.Errorf("ImportUpTo(%q) = %d, %v; want %d files", tc.max, n, err, len(tc.want))
		}
		var got []string
		for _, f := range r.List("") {
			got = append(got, f.Name)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("ImportUpTo(%q) stored %v, want %v", tc.max, got, tc.want)
		}
	}
}

func TestImportUpToStopsWhenCancelled(t *testing.T) {
	src := bundle(t, map[string]string{
		"ovp-agent_0.2.0_linux_amd64": "a",
		"ovp-agent_0.2.0_linux_arm64": "b",
	})
	r, err := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if n, err := r.ImportUpTo(ctx, src, ""); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("ImportUpTo with a cancelled context = %d, %v; want 0, context.Canceled", n, err)
	}
	if got := r.List(""); len(got) != 0 {
		t.Fatalf("a cancelled import stored %+v", got)
	}
}

func TestListNewestAndSumsRespectMinVersion(t *testing.T) {
	r := openRepo(t, map[string]string{
		"ovp-agent_0.1.0_linux_amd64":  "old",
		"ovp-agent_0.9.0_linux_amd64":  "nine",
		"ovp-agent_0.10.0_linux_amd64": "ten",
		"ovp-agent_0.10.0_linux_arm64": "ten-arm64",
	})
	var names []string
	for _, f := range r.List("0.9.0") {
		names = append(names, f.Name)
	}
	want := "ovp-agent_0.9.0_linux_amd64,ovp-agent_0.10.0_linux_amd64,ovp-agent_0.10.0_linux_arm64"
	if strings.Join(names, ",") != want {
		t.Errorf("List = %v", names)
	}

	newest, ok := r.Newest("linux", "amd64", "0.9.0")
	if !ok || newest.Version != "0.10.0" {
		t.Errorf("Newest = %+v, %v", newest, ok)
	}
	if _, ok := r.Newest("linux", "riscv64", "0.0.0"); ok {
		t.Error("Newest must report false when no file matches")
	}

	sums := string(r.Sums("0.10.0"))
	ten := sha256.Sum256([]byte("ten"))
	if !strings.Contains(sums, hex.EncodeToString(ten[:])+"  ovp-agent_0.10.0_linux_amd64\n") {
		t.Errorf("Sums missing the 0.10.0 amd64 line:\n%s", sums)
	}
	if strings.Contains(sums, "0.9.0") || strings.Contains(sums, "0.1.0") {
		t.Errorf("Sums lists versions below the minimum:\n%s", sums)
	}
}

func TestFetchDownloadsVerifiesAndExtracts(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.Publish("0.3.0", map[string][]byte{
		"ovp-agent_0.3.0_linux_armv7.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("armv7-binary"), "LICENSE": []byte("x")}),
		"ovp-agent_0.3.0_windows_amd64.zip":  ghtest.Zip(map[string][]byte{"ovp-agent.exe": []byte("win-binary")}),
	})
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))

	f, err := r.Fetch(context.Background(), c, rel, "linux", "armv7")
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "ovp-agent_0.3.0_linux_armv7" {
		t.Errorf("Name = %q", f.Name)
	}
	if b, _ := os.ReadFile(r.Path(f)); string(b) != "armv7-binary" {
		t.Errorf("content = %q", b)
	}
	w, err := r.Fetch(context.Background(), c, rel, "windows", "amd64")
	if err != nil || w.Name != "ovp-agent_0.3.0_windows_amd64.exe" {
		t.Fatalf("windows fetch = %+v, %v", w, err)
	}

	before := len(gh.Requests())
	if _, err := r.Fetch(context.Background(), c, rel, "linux", "armv7"); err != nil {
		t.Fatal(err)
	}
	if len(gh.Requests()) != before {
		t.Error("Fetch must not download a file the repository already has")
	}
}

func TestFetchRejectsTamperedRelease(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.Publish("0.3.0", map[string][]byte{
		"ovp-agent_0.3.0_linux_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("good")}),
	})
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, _ := c.Latest(context.Background())
	gh.Replace("ovp-agent_0.3.0_linux_amd64.tar.gz", ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("evil")}))

	root := filepath.Join(t.TempDir(), "agents")
	r, _ := OpenRepo(root)
	if _, err := r.Fetch(context.Background(), c, rel, "linux", "amd64"); err == nil {
		t.Fatal("expected an error for a tampered archive")
	}
	if _, ok := r.Lookup("0.3.0", "linux", "amd64"); ok {
		t.Fatal("a tampered file must never enter the repository")
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		t.Errorf("leftover entry in repository root: %s", e.Name())
	}
}

func TestParseAgentFileNameOnlyAcceptsBuiltTargets(t *testing.T) {
	for _, good := range []string{
		"ovp-agent_0.2.0_linux_amd64", "ovp-agent_0.2.0_linux_arm64", "ovp-agent_0.2.0_linux_armv7",
		"ovp-agent_0.2.0_linux_386", "ovp-agent_0.2.0_linux_riscv64", "ovp-agent_0.2.0_linux_mipsle",
		"ovp-agent_0.2.0_linux_mips", "ovp-agent_0.2.0_windows_amd64.exe", "ovp-agent_0.2.0_windows_arm64.exe",
		"ovp-agent_0.2.0_darwin_amd64", "ovp-agent_0.2.0_darwin_arm64", "ovp-agent_1.0.0-rc.1_linux_amd64",
		"ovp-agent_0.2.0_freebsd_amd64",
	} {
		if _, _, _, ok := ParseAgentFileName(good); !ok {
			t.Errorf("ParseAgentFileName(%q) rejected a released target", good)
		}
	}
	for _, bad := range []string{
		"ovp-agent_0.2.0_windows_mips.exe", // never built
		"ovp-agent_0.2.0_windows_386.exe",
		"ovp-agent_0.2.0_darwin_riscv64",
		"ovp-agent_0.2.0_freebsd_arm64", // FreeBSD is built for amd64 only
		"ovp-agent_v0.2.0_linux_amd64",  // versions are stored without the "v"
		".tmp-123",
	} {
		if _, _, _, ok := ParseAgentFileName(bad); ok {
			t.Errorf("ParseAgentFileName(%q) accepted a bad name", bad)
		}
	}
}

func TestStoredBinariesAreExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits")
	}
	r, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "ovp-agent_0.2.0_linux_amd64"), []byte("bin"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Import(src); err != nil {
		t.Fatal(err)
	}
	f, _ := r.Lookup("0.2.0", "linux", "amd64")
	fi, err := os.Stat(r.Path(f))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", fi.Mode().Perm())
	}
}

func TestImportSkipsSymlinksAndDirectories(t *testing.T) {
	r, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	src := bundle(t, map[string]string{"target": "secret"})
	if err := os.Mkdir(filepath.Join(src, "ovp-agent_0.2.0_linux_arm64"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(src, "target"), filepath.Join(src, "ovp-agent_0.2.0_linux_amd64")); err != nil {
		t.Logf("symlinks unavailable here (%v); only the directory case is checked", err)
	}
	if n, err := r.Import(src); err != nil || n != 0 {
		t.Fatalf("Import = %d, %v; want nothing imported", n, err)
	}
	if got := r.List(""); len(got) != 0 {
		t.Errorf("List = %+v", got)
	}
}

func TestOpenRepoIgnoresStrayFilesAndCleansTempFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agents")
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("0.2.0/ovp-agent_0.2.0_linux_amd64", "good")
	write("0.2.0/ovp-agent_0.3.0_linux_amd64", "wrong version dir")
	write("0.2.0/README", "not an agent")
	write("0.2.0/.tmp-123", "half-written")
	write(".fetch-123/x/ovp-agent", "leftover download")
	write(".keep/ovp-agent_0.2.0_linux_arm64", "other dot dir")
	write("ovp-agent_0.2.0_linux_386", "not in a version dir")

	r, err := OpenRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range r.List("") {
		names = append(names, f.Name)
	}
	if len(names) != 1 || names[0] != "ovp-agent_0.2.0_linux_amd64" {
		t.Errorf("indexed %v, want only ovp-agent_0.2.0_linux_amd64", names)
	}
	if _, err := os.Lstat(filepath.Join(root, ".fetch-123")); !os.IsNotExist(err) {
		t.Errorf("leftover .fetch-* dir not removed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "0.2.0", ".tmp-123")); !os.IsNotExist(err) {
		t.Errorf("leftover .tmp-* file not removed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".keep")); err != nil {
		t.Errorf("unrelated dot dir was touched: %v", err)
	}
}

func TestFetchValidatesReleaseAndArchive(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	good := ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("binary")})
	gh.Publish("0.3.0", map[string][]byte{
		"ovp-agent_0.3.0_linux_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"LICENSE": []byte("x")}),
		"ovp-agent_0.3.0_linux_arm64.tar.gz": ghtest.TarGz(map[string][]byte{"sub/ovp-agent": []byte("nested")}),
		"ovp-agent_0.3.0_linux_386.tar.gz":   ghtest.TarGz(map[string][]byte{"ovp-agent.exe": []byte("wrong name")}),
		// Signed assets for targets the repository must refuse anyway, so a
		// missing target guard would show up as a download.
		"ovp-agent_0.3.0_windows_mips.zip":   ghtest.Zip(map[string][]byte{"ovp-agent.exe": []byte("binary")}),
		"ovp-agent_0.3.0_plan9_amd64.tar.gz": good,
		"ovp-agent_v0.3.0_linux_mips.tar.gz": good,
		"ovp-agent_latest_linux_mips.tar.gz": good,
	})
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Releases whose version is wrong but whose assets exist under that
	// version, so a missing version guard would show up as a download.
	withVersion := func(v string) *ghrelease.Release {
		return &ghrelease.Release{Version: v, Assets: rel.Assets}
	}
	root := filepath.Join(t.TempDir(), "agents")
	r, _ := OpenRepo(root)

	for _, tc := range []struct {
		name       string
		rel        *ghrelease.Release
		goos, arch string
		wantErr    string
		preNetwork bool
	}{
		{"no binary in archive", rel, "linux", "amd64", "has no top-level ovp-agent", false},
		{"binary not at the top level", rel, "linux", "arm64", "has no top-level ovp-agent", false},
		{"binary with the wrong name", rel, "linux", "386", "has no top-level ovp-agent", false},
		{"unsupported target", rel, "windows", "mips", "no agent build for windows/mips", true},
		{"unknown os", rel, "plan9", "amd64", "no agent build for plan9/amd64", true},
		{"invalid version", withVersion("latest"), "linux", "mips", "invalid version", true},
		{"v-prefixed version", withVersion("v0.3.0"), "linux", "mips", "invalid version", true},
	} {
		before := len(gh.Requests())
		f, err := r.Fetch(context.Background(), c, tc.rel, tc.goos, tc.arch)
		switch {
		case err == nil:
			t.Errorf("%s: Fetch = %+v, want an error", tc.name, f)
		case !strings.HasPrefix(err.Error(), "update: ") || !strings.Contains(err.Error(), tc.wantErr):
			t.Errorf("%s: error %q, want it to start with \"update: \" and mention %q", tc.name, err, tc.wantErr)
		}
		if after := len(gh.Requests()); tc.preNetwork && after != before {
			t.Errorf("%s: Fetch sent %d requests, want none", tc.name, after-before)
		}
	}
	if got := r.List(""); len(got) != 0 {
		t.Errorf("List = %+v, want nothing stored", got)
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		t.Errorf("leftover entry in repository root: %s", e.Name())
	}
}

func TestConcurrentFetchOfTheSameFile(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.Publish("0.3.0", map[string][]byte{
		"ovp-agent_0.3.0_linux_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("amd64-binary")}),
	})
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "agents")
	r, _ := OpenRepo(root)

	const n = 8
	results := make([]AgentFile, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			results[i], errs[i] = r.Fetch(context.Background(), c, rel, "linux", "amd64")
		}()
		go func() { // readers, like the /dl/ handler
			defer wg.Done()
			r.List("")
			r.Sums("")
			if f, ok := r.Lookup("0.3.0", "linux", "amd64"); ok {
				if b, err := os.ReadFile(r.Path(f)); err != nil || string(b) != "amd64-binary" {
					t.Errorf("reader saw %q, %v", b, err)
				}
			}
		}()
	}
	wg.Wait()

	for i := range n {
		if errs[i] != nil {
			t.Fatalf("Fetch %d: %v", i, errs[i])
		}
		if results[i] != results[0] {
			t.Errorf("Fetch %d = %+v, want %+v", i, results[i], results[0])
		}
	}
	if b, _ := os.ReadFile(r.Path(results[0])); string(b) != "amd64-binary" {
		t.Errorf("content = %q", b)
	}
	if got := r.List(""); len(got) != 1 {
		t.Errorf("List = %+v, want one file", got)
	}
	rootEntries, _ := os.ReadDir(root)
	if len(rootEntries) != 1 || rootEntries[0].Name() != "0.3.0" {
		t.Errorf("repository root = %v, want only 0.3.0", rootEntries)
	}
	files, _ := os.ReadDir(filepath.Join(root, "0.3.0"))
	if len(files) != 1 || files[0].Name() != "ovp-agent_0.3.0_linux_amd64" {
		t.Errorf("version dir = %v, want only the binary", files)
	}
}

func TestAddKeepsTheFileThatWonTheRace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agents")
	r, _ := OpenRepo(root)
	src := bundle(t, map[string]string{"a": "first", "b": "second"})
	const name = "ovp-agent_0.2.0_linux_amd64"
	first, added, err := r.add(filepath.Join(src, "a"), name)
	if err != nil || !added {
		t.Fatalf("first add = %+v, %v, %v", first, added, err)
	}
	// A second add that got past the caller's presence check must not
	// replace or corrupt the stored file.
	second, added, err := r.add(filepath.Join(src, "b"), name)
	if err != nil || added || second != first {
		t.Fatalf("second add = %+v, %v, %v; want %+v, false, nil", second, added, err, first)
	}
	if b, _ := os.ReadFile(r.Path(first)); string(b) != "first" {
		t.Errorf("content = %q", b)
	}
	files, _ := os.ReadDir(filepath.Join(root, "0.2.0"))
	if len(files) != 1 {
		t.Errorf("version dir = %v, want only the binary", files)
	}
}

func TestSumsMatchListAndParse(t *testing.T) {
	r := openRepo(t, map[string]string{
		"ovp-agent_0.2.0_linux_amd64":          "a",
		"ovp-agent_0.2.0_windows_arm64.exe":    "b",
		"ovp-agent_1.0.0-rc.1_linux_mips":      "c",
		"ovp-agent_1.0.0+build.7_darwin_arm64": "d",
	})
	list := r.List("")
	parsed := ghrelease.ParseSums(r.Sums(""))
	if len(list) != 4 || len(parsed) != len(list) {
		t.Fatalf("List has %d files, ParseSums found %d:\n%s", len(list), len(parsed), r.Sums(""))
	}
	for _, f := range list {
		if parsed[f.Name] != f.SHA256 {
			t.Errorf("ParseSums[%s] = %q, want %q", f.Name, parsed[f.Name], f.SHA256)
		}
	}
}

func TestPreReleasesSortBelowTheirRelease(t *testing.T) {
	r := openRepo(t, map[string]string{
		"ovp-agent_1.0.0_linux_amd64":      "release",
		"ovp-agent_1.0.0-rc.1_linux_amd64": "rc",
		"ovp-agent_0.9.0_linux_amd64":      "old",
	})
	var names []string
	for _, f := range r.List("") {
		names = append(names, f.Version)
	}
	if got := strings.Join(names, ","); got != "0.9.0,1.0.0-rc.1,1.0.0" {
		t.Errorf(`List("") versions = %s`, got)
	}
	if got := r.List("1.0.0"); len(got) != 1 || got[0].Version != "1.0.0" {
		t.Errorf(`List("1.0.0") = %+v, want only 1.0.0`, got)
	}
	if f, ok := r.Newest("linux", "amd64", ""); !ok || f.Version != "1.0.0" {
		t.Errorf("Newest = %+v, %v; want 1.0.0", f, ok)
	}
}

func TestOpenRepoSkipsUnreadableFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agents")
	dir := filepath.Join(root, "0.2.0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"ovp-agent_0.2.0_linux_amd64": "readable",
		"ovp-agent_0.2.0_linux_arm64": "unreadable",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	makeUnreadable(t, filepath.Join(dir, "ovp-agent_0.2.0_linux_arm64"))

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	r, err := OpenRepo(root)
	slog.SetDefault(prev)
	if err != nil {
		t.Fatalf("OpenRepo must not fail on an unreadable file: %v", err)
	}
	if !strings.Contains(logs.String(), "skipping unreadable agent file") || !strings.Contains(logs.String(), "ovp-agent_0.2.0_linux_arm64") {
		t.Errorf("expected a warning about the unreadable file, got %q", logs.String())
	}
	if _, ok := r.Lookup("0.2.0", "linux", "amd64"); !ok {
		t.Error("readable file missing from the index")
	}
	if _, ok := r.Lookup("0.2.0", "linux", "arm64"); ok {
		t.Error("unreadable file must be left out of the index")
	}
}
