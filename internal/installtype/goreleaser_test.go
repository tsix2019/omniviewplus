package installtype

import (
	"bytes"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The package-manager manifests GoReleaser generates (.goreleaser.yaml,
// plan p3-04 Task 6) must name what this package recognises, and GoReleaser
// must only generate them: the separate packages job of the release
// workflow pushes them after the release is published (decision P3-l).

const goreleaserConfig = "../../.goreleaser.yaml"

type grRepo struct {
	Owner       string         `yaml:"owner"`
	Name        string         `yaml:"name"`
	Token       string         `yaml:"token"`
	Branch      string         `yaml:"branch"`
	Git         map[string]any `yaml:"git"`
	PullRequest map[string]any `yaml:"pull_request"`
}

type grPublisher struct {
	Name              string    `yaml:"name"`
	IDs               []string  `yaml:"ids"`
	Binaries          []string  `yaml:"binaries"`
	Directory         string    `yaml:"directory"`
	Service           string    `yaml:"service"`
	PackageIdentifier string    `yaml:"package_identifier"`
	SkipUpload        yaml.Node `yaml:"skip_upload"`
	Repository        grRepo    `yaml:"repository"`
	URLTemplate       string    `yaml:"url_template"`
	Hooks             struct {
		Pre  map[string]string `yaml:"pre"`
		Post map[string]string `yaml:"post"`
	} `yaml:"hooks"`
	Uninstall         map[string]any `yaml:"uninstall"`
	Zap               map[string]any `yaml:"zap"`
	Caveats           string         `yaml:"caveats"`
	PostInstall       []string       `yaml:"post_install"`
	InstallationNotes string         `yaml:"installation_notes"`
}

type grFile struct {
	Archives []struct {
		ID              string   `yaml:"id"`
		IDs             []string `yaml:"ids"`
		Formats         []string `yaml:"formats"`
		FormatOverrides []struct {
			Goos    string   `yaml:"goos"`
			Formats []string `yaml:"formats"`
		} `yaml:"format_overrides"`
	} `yaml:"archives"`
	HomebrewCasks []grPublisher `yaml:"homebrew_casks"`
	Scoops        []grPublisher `yaml:"scoops"`
	Winget        []grPublisher `yaml:"winget"`
}

func readGoreleaser(t *testing.T) ([]byte, grFile) {
	t.Helper()
	raw, err := os.ReadFile(goreleaserConfig)
	if err != nil {
		t.Fatal(err)
	}
	var f grFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return raw, f
}

// One manifest per manager, each for the agent archives only, under the
// names UpgradeCommand prints.
func TestGoreleaserManifestsMatchUpgradeCommands(t *testing.T) {
	_, f := readGoreleaser(t)
	if len(f.HomebrewCasks) != 1 || len(f.Scoops) != 1 || len(f.Winget) != 1 {
		t.Fatalf("want one homebrew_casks, scoops and winget entry, got %d, %d, %d", len(f.HomebrewCasks), len(f.Scoops), len(f.Winget))
	}
	cask, scoop, winget := f.HomebrewCasks[0], f.Scoops[0], f.Winget[0]

	// "brew upgrade --cask ovp-agent", "scoop update ovp-agent".
	if cask.Name != "ovp-agent" || !slices.Equal(cask.Binaries, []string{"ovp-agent"}) {
		t.Errorf("cask name %q binaries %v, want ovp-agent", cask.Name, cask.Binaries)
	}
	if scoop.Name != "ovp-agent" {
		t.Errorf("scoop name %q, want ovp-agent", scoop.Name)
	}
	// "winget upgrade --id <wingetAgentID>".
	if winget.PackageIdentifier != wingetAgentID {
		t.Errorf("winget package_identifier %q, want wingetAgentID %q", winget.PackageIdentifier, wingetAgentID)
	}
	// The Homebrew tap layout users tap with the full URL.
	if cask.Directory != "Casks" || cask.Repository.Owner != "tsix2019" || cask.Repository.Name != "omniviewplus-packages" {
		t.Errorf("cask goes to %s/%s %s, want tsix2019/omniviewplus-packages Casks", cask.Repository.Owner, cask.Repository.Name, cask.Directory)
	}
	if scoop.Directory != "" || scoop.Repository.Owner != "tsix2019" || scoop.Repository.Name != "omniviewplus-packages" {
		t.Errorf("scoop manifest goes to %s/%s %q, want the root of tsix2019/omniviewplus-packages", scoop.Repository.Owner, scoop.Repository.Name, scoop.Directory)
	}
	for name, p := range map[string]grPublisher{"homebrew_casks": cask, "scoops": scoop, "winget": winget} {
		if !slices.Equal(p.IDs, []string{"agent"}) {
			t.Errorf("%s: ids %v, want [agent]: only the agent is packaged", name, p.IDs)
		}
		// The default URL is the release asset; another one would not be
		// the file SHA256SUMS signs.
		if p.URLTemplate != "" {
			t.Errorf("%s: url_template %q, want the default release URL", name, p.URLTemplate)
		}
	}

	// Windows keeps the package-manager marker (P3-k): a service is set up
	// with "ovp-agent install", which has to be run again after an upgrade
	// so that the service runs the new copy. Homebrew points to install.sh.
	for name, text := range map[string]string{"scoops post_install": strings.Join(scoop.PostInstall, "\n"), "winget installation_notes": winget.InstallationNotes} {
		if !strings.Contains(text, "ovp-agent install --hub HUB_URL --enroll-token TOKEN") || !strings.Contains(text, `run "ovp-agent install" again`) {
			t.Errorf("%s = %q, want the service setup and the re-install after an upgrade", name, text)
		}
	}
	if !strings.Contains(cask.Caveats, "command only") || !strings.Contains(cask.Caveats, "install script") {
		t.Errorf("cask caveats = %q, want the command-line-only note and the install script", cask.Caveats)
	}

	// Scoop and WinGet install the Windows zip, the cask the tar.gz.
	var agent bool
	for _, a := range f.Archives {
		if a.ID != "agent" {
			continue
		}
		agent = true
		if !slices.Equal(a.IDs, []string{"agent"}) || !slices.Equal(a.Formats, []string{"tar.gz"}) ||
			len(a.FormatOverrides) != 1 || a.FormatOverrides[0].Goos != "windows" || !slices.Equal(a.FormatOverrides[0].Formats, []string{"zip"}) {
			t.Errorf("agent archive: %+v", a)
		}
	}
	if !agent {
		t.Error("no archive with id agent")
	}
}

// P3-k: the cask ships the command-line tool only. Its one hook removes the
// quarantine attribute from that binary; nothing registers a service.
func TestGoreleaserCaskIsCommandLineOnly(t *testing.T) {
	_, f := readGoreleaser(t)
	if len(f.HomebrewCasks) != 1 {
		t.Fatalf("want one homebrew_casks entry, got %d", len(f.HomebrewCasks))
	}
	cask := f.HomebrewCasks[0]
	if cask.Service != "" || cask.Uninstall != nil || cask.Zap != nil || cask.Hooks.Pre != nil {
		t.Errorf("cask: service %q uninstall %v zap %v pre-hooks %v, want none", cask.Service, cask.Uninstall, cask.Zap, cask.Hooks.Pre)
	}
	want := `on_macos do
  run "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "{{ .StagedPath }}/ovp-agent"]
end
`
	if !reflect.DeepEqual(cask.Hooks.Post, map[string]string{"install_steps": want}) {
		t.Errorf("cask post hooks = %q, want only install_steps %q", cask.Hooks.Post, want)
	}
}

// P3-l: GoReleaser never pushes a manifest, and no token reaches it.
func TestGoreleaserOnlyGeneratesManifests(t *testing.T) {
	raw, f := readGoreleaser(t)
	for name, list := range map[string][]grPublisher{"homebrew_casks": f.HomebrewCasks, "scoops": f.Scoops, "winget": f.Winget} {
		for _, p := range list {
			// A literal true: a template ("auto", an env check) would push
			// when its condition holds.
			if p.SkipUpload.Kind != yaml.ScalarNode || p.SkipUpload.Tag != "!!bool" || p.SkipUpload.Value != "true" {
				t.Errorf("%s %s: skip_upload must be the literal true, got %q", name, p.Name, p.SkipUpload.Value)
			}
			r := p.Repository
			if r.Token != "" || r.Git != nil || r.PullRequest != nil || r.Branch != "" {
				t.Errorf("%s %s: repository must name the target only (no token, git, pull_request or branch): %+v", name, p.Name, r)
			}
		}
	}

	// No secret goes through a template, which GoReleaser may log: the
	// signing key reaches relsign only through the inherited environment,
	// and the packages token never reaches GoReleaser at all.
	if bytes.Contains(raw, []byte("OVP_PKG_REPO_TOKEN")) {
		t.Error(".goreleaser.yaml mentions OVP_PKG_REPO_TOKEN")
	}
	envTemplate := regexp.MustCompile(`\{\{[^}]*(\.Env\b|\benv\b|envOrDefault|isEnvSet)[^}]*\}\}`)
	if m := envTemplate.Find(withoutPushRelayURL(t, raw)); m != nil {
		t.Errorf(".goreleaser.yaml reads the environment in a template: %s", m)
	}
}

// pushRelayTemplate is the one environment read .goreleaser.yaml may have:
// the hub's built-in push relay (p4-01 Task 9, preflight A3). It is not a
// secret: release.yml takes it from the variables of environment "release",
// and it ends up readable in every hub binary.
const pushRelayTemplate = `{{ envOrDefault "OVP_PUSH_RELAY_URL" "" }}`

// withoutPushRelayURL checks the push relay template is used only as the
// last -X of the hub build, never by the agent (B12), and that release.yml
// never feeds it a secret; it returns raw without that template.
func withoutPushRelayURL(t *testing.T, raw []byte) []byte {
	t.Helper()
	var f struct {
		Builds []struct {
			ID      string   `yaml:"id"`
			Ldflags []string `yaml:"ldflags"`
		} `yaml:"builds"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	want := "-X github.com/tsix2019/omniviewplus/proto/meta.PushRelayURL=" + pushRelayTemplate
	for _, b := range f.Builds {
		has := slices.ContainsFunc(b.Ldflags, func(l string) bool { return strings.Contains(l, "PushRelayURL") })
		switch {
		case b.ID == "hub" && (len(b.Ldflags) == 0 || b.Ldflags[len(b.Ldflags)-1] != want):
			t.Errorf("hub build: the last ldflag must be %q, got %q", want, b.Ldflags)
		case b.ID != "hub" && has:
			t.Errorf("build %s sets PushRelayURL: only ovp-hub gets the push relay", b.ID)
		}
	}
	if n := bytes.Count(raw, []byte(pushRelayTemplate)); n != 1 {
		t.Errorf(".goreleaser.yaml uses %s %d times, want once", pushRelayTemplate, n)
	}

	wf, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(wf, []byte("OVP_PUSH_RELAY_URL: ${{ vars.OVP_PUSH_RELAY_URL }}")) ||
		regexp.MustCompile(`secrets\.OVP_PUSH_RELAY_URL|OVP_PUSH_RELAY_URL:\s*\$\{\{\s*secrets\.`).Match(wf) {
		t.Error("release.yml must set OVP_PUSH_RELAY_URL from vars.OVP_PUSH_RELAY_URL and never from a secret")
	}
	return bytes.Replace(raw, []byte(pushRelayTemplate), nil, 1)
}

// Every top-level key of the config is one that has been reviewed: a new
// publisher (brews, nix, aurs, chocolateys, blobs, uploads, announce, ...)
// would push from inside GoReleaser, which only the release, the version
// tags of the images and nothing else may do.
func TestGoreleaserHasNoOtherPublishers(t *testing.T) {
	raw, _ := readGoreleaser(t)
	var top map[string]any
	if err := yaml.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	allowed := []string{
		"version", "project_name", "before", "builds", "archives", "checksum", "signs",
		"snapshot", "changelog", "release", "dockers_v2",
		"homebrew_casks", "scoops", "winget",
	}
	var extra []string
	for k := range top {
		if !slices.Contains(allowed, k) {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	if len(extra) > 0 {
		t.Errorf("unreviewed top-level keys in .goreleaser.yaml: %s", strings.Join(extra, ", "))
	}
}
