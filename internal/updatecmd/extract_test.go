package updatecmd

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

// ownExtract is the extractor the build selected, before TestMain swaps it.
var ownExtract = extractOwn

// The tests publish archives for other OSes than the one they run on (a
// linux/armv7 hub, a windows/amd64 agent), so they extract both formats.
// Production binaries only ever fetch their own OS's archive and link only
// that format.
func TestMain(m *testing.M) {
	extractOwn = ghrelease.Extract
	os.Exit(m.Run())
}

// The build links the format ArchiveName gives this OS, and only that one.
func TestOwnExtractorMatchesTheReleaseFormat(t *testing.T) {
	files := map[string][]byte{"ovp-agent": []byte("agent")}
	own := ghrelease.ArchiveName("ovp-agent", "0.2.0", runtime.GOOS, "amd64")
	other := ghrelease.ArchiveName("ovp-agent", "0.2.0", "linux", "amd64")
	data, otherData := ghtest.TarGz(files), ghtest.Zip(files)
	if runtime.GOOS == "windows" {
		data, otherData = ghtest.Zip(files), ghtest.TarGz(files)
	} else {
		other = ghrelease.ArchiveName("ovp-agent", "0.2.0", "windows", "amd64")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, own), data, 0o644)
	os.WriteFile(filepath.Join(dir, other), otherData, 0o644)

	if got, err := ownExtract(filepath.Join(dir, own), filepath.Join(dir, "own")); err != nil || len(got) != 1 {
		t.Errorf("own format %s: %v, %v", own, got, err)
	}
	if _, err := ownExtract(filepath.Join(dir, other), filepath.Join(dir, "other")); err == nil {
		t.Errorf("the other format %s must be refused", other)
	}
}
