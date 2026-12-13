package nas

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The OmniViewPlus app store source for CasaOS and ZimaOS (plan 3 Task 7),
// in IceWhaleTech's v2 store protocol (CasaOS-AppStore docs/specs, checked
// 2026-12-13). Both Compose files also go through loadCompose and so through
// the shared checks (decision P3-g).

const casaDir = "packaging/casaos"

func TestCasaOSStoreFiles(t *testing.T) {
	var cfg struct {
		Version     int               `json:"version"`
		StoreID     string            `json:"store_id"`
		Name        map[string]string `json:"name"`
		Description map[string]string `json:"description"`
		Maintainer  string            `json:"maintainer"`
		URL         string            `json:"url"`
	}
	dec := json.NewDecoder(strings.NewReader(string(readRepoFile(t, casaDir+"/store-config.json"))))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Version != 2 || cfg.StoreID != "omniviewplus" || cfg.Name["en_US"] == "" || cfg.Name["zh_CN"] == "" || cfg.Maintainer == "" {
		t.Errorf("store-config.json = %+v", cfg)
	}
	var langs []string
	if err := json.Unmarshal(readRepoFile(t, casaDir+"/supported-languages.json"), &langs); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(langs, []string{"en_US", "zh_CN"}) {
		t.Errorf("supported-languages.json = %v", langs)
	}
}

// casaCategories are the categories of the v2 store protocol.
var casaCategories = []string{"Media", "Productivity", "Home", "Networking", "AI", "Finance", "Social", "Developer", "Others"}

// casaArchitectures are the platforms both images are published for
// (Global Constraints). The store build fails when a declared architecture is
// missing from an image.
var casaArchitectures = []string{"amd64", "arm64"}

// casaApp loads one app of the store source and checks its x-casaos block.
// It returns the file, its main service and the raw service-level x-casaos.
func casaApp(t *testing.T, dir, name, id string) (composeFile, composeService, map[string]any) {
	t.Helper()
	file := casaDir + "/Apps/" + dir + "/docker-compose.yml"
	c := loadCompose(t, file) // the shared checks for every service
	x := c.XCasaOS
	main, _ := x["main"].(string)
	if c.Name != name || x["id"] != id || len(c.Services) != 1 {
		t.Errorf("%s: name %q, x-casaos.id %v, %d services", file, c.Name, x["id"], len(c.Services))
	}
	for _, k := range []string{"title", "tagline", "description"} {
		m, _ := x[k].(map[string]any)
		if m["en_US"] == nil || m["zh_CN"] == nil {
			t.Errorf("%s: x-casaos.%s needs en_US and zh_CN", file, k)
		}
	}
	if cat, _ := x["category"].(string); !slices.Contains(casaCategories, cat) {
		t.Errorf("%s: category %v is not a v2 category", file, x["category"])
	}
	if x["version"] != "0.0.0" {
		t.Errorf("%s: x-casaos.version = %v, want the placeholder \"0.0.0\" (set-version.sh pins it)", file, x["version"])
	}
	var arch []string
	for _, a := range asList(x["architectures"]) {
		s, _ := a.(string)
		arch = append(arch, s)
	}
	if !slices.Equal(arch, casaArchitectures) {
		t.Errorf("%s: architectures %v, want %v", file, arch, casaArchitectures)
	}
	if icon, _ := x["icon"].(string); icon != rawBase+casaDir+"/Apps/"+dir+"/icon.png" {
		t.Errorf("%s: icon = %q", file, icon)
	}
	if _, err := os.Stat(repoPath(casaDir + "/Apps/" + dir + "/icon.png")); err != nil {
		t.Error(err)
	}
	for _, s := range asList(x["screenshot_link"]) {
		p, _ := s.(string)
		if _, err := os.Stat(repoPath(casaDir + "/Apps/" + dir + "/" + p)); p == "" || err != nil {
			t.Errorf("%s: screenshot %v: %v", file, s, err)
		}
	}
	svc := service(t, file, c, main)

	// Service-level x-casaos (the legacy CasaOS UI shows these
	// descriptions): every variable it describes exists.
	var raw struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal(readRepoFile(t, file), &raw); err != nil {
		t.Fatal(err)
	}
	sx, _ := raw.Services[main]["x-casaos"].(map[string]any)
	for _, e := range asList(sx["envs"]) {
		m, _ := e.(map[string]any)
		name, _ := m["container"].(string)
		if _, ok := svc.Environment[name]; !ok {
			t.Errorf("%s: x-casaos.envs describes %q, which the service does not set", file, name)
		}
	}
	return c, svc, sx
}

func asList(v any) []any { l, _ := v.([]any); return l }

func TestCasaOSApps(t *testing.T) {
	const hubFile = casaDir + "/Apps/OmniViewPlusHub/docker-compose.yml"
	hc, hub, _ := casaApp(t, "OmniViewPlusHub", "omniviewplus-hub", "io.github.tsix2019.omniviewplus.hub")
	checkHub(t, hubFile, hub)
	if hub.Image != hubImage+"latest" || !slices.Equal(hub.Ports, []string{"4399:4399"}) {
		t.Errorf("hub image %q, ports %v", hub.Image, hub.Ports)
	}
	x := hc.XCasaOS
	if x["index"] != "/" || x["port_map"] != "4399" || x["scheme"] != "http" {
		t.Errorf("hub: index %v, port_map %v (must be the string \"4399\"), scheme %v", x["index"], x["port_map"], x["scheme"])
	}
	// Same hub settings as deploy/docker-compose.yml (D20, D41).
	for _, k := range []string{"OVP_PUBLIC_URL", "OVP_TRUSTED_PROXIES", "OVP_UPDATE_CHECK"} {
		if _, ok := hub.Environment[k]; !ok {
			t.Errorf("%s: %s is not listed", hubFile, k)
		}
	}

	const agentFile = casaDir + "/Apps/OmniViewPlusAgent/docker-compose.yml"
	ac, agent, sx := casaApp(t, "OmniViewPlusAgent", "omniviewplus-agent", "io.github.tsix2019.omniviewplus.agent")
	checkAgent(t, agentFile, agent)
	checkSocketOptIn(t, agentFile)
	if agent.Image != agentImage+"latest" {
		t.Errorf("agent image %q", agent.Image)
	}
	// The agent has no web page: no index or port_map (like playit-agent in
	// the official store).
	for _, k := range []string{"index", "port_map", "scheme"} {
		if _, ok := ac.XCasaOS[k]; ok {
			t.Errorf("agent: x-casaos.%s set, but the agent has no web page", k)
		}
	}
	// Users fill these in in the app settings; the file leaves them empty.
	var described []string
	for _, e := range asList(sx["envs"]) {
		m, _ := e.(map[string]any)
		name, _ := m["container"].(string)
		described = append(described, name)
	}
	for _, k := range []string{"OVP_HUB", "OVP_TOKEN", "OVP_ENROLL_TOKEN", "OVP_NAME"} {
		if v, ok := agent.Environment[k]; !ok || v != "" {
			t.Errorf("agent: %s = %q (listed %v), want listed and empty", k, v, ok)
		}
		if !slices.Contains(described, k) {
			t.Errorf("agent: x-casaos.envs does not describe %s", k)
		}
	}
	tips, _ := ac.XCasaOS["tips"].(map[string]any)
	before, _ := tips["before_install"].(map[string]any)
	for _, lang := range []string{"en_US", "zh_CN"} {
		tip, _ := before[lang].(string)
		if !strings.Contains(tip, "OVP_HUB") {
			t.Errorf("agent: tips.before_install.%s must say how to set OVP_HUB and a token", lang)
		}
	}
	if tip, _ := before["en_US"].(string); !strings.Contains(tip, "root-equivalent") {
		t.Errorf("agent: tips.before_install.en_US must carry the Docker socket warning (root-equivalent)")
	}
}

func TestCasaOSSetVersion(t *testing.T) {
	needShell(t, "sed", "grep", "mv")
	store := t.TempDir()
	apps := []string{"OmniViewPlusHub", "OmniViewPlusAgent"}
	orig := map[string]string{}
	for _, dir := range apps {
		orig[dir] = string(readRepoFile(t, casaDir+"/Apps/"+dir+"/docker-compose.yml"))
		writeExecutable(t, filepath.Join(store, "Apps", dir, "docker-compose.yml"), orig[dir])
	}
	if out, err := runScript(t, nil, casaDir+"/set-version.sh", "1.2.3", store); err != nil {
		t.Fatalf("set-version.sh: %v\n%s", err, out)
	}
	for _, dir := range apps {
		b, err := os.ReadFile(filepath.Join(store, "Apps", dir, "docker-compose.yml"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(b)
		want := strings.Replace(orig[dir], `version: "0.0.0"`, `version: "1.2.3"`, 1)
		want = strings.Replace(want, ":latest\n", ":1.2.3\n", 1)
		if got != want {
			t.Errorf("%s: set-version.sh changed more or less than the image tag and x-casaos.version:\n%s", dir, got)
		}
		// The pinned file is still a valid app for the shared checks.
		c, doc, err := decodeCompose(b)
		if err != nil {
			t.Fatal(err)
		}
		checkCompose(t, dir+" (pinned)", c, doc)
		if c.XCasaOS["version"] != "1.2.3" {
			t.Errorf("%s: version %v", dir, c.XCasaOS["version"])
		}
		for _, s := range slices.Collect(maps.Values(c.Services)) {
			if !strings.HasSuffix(s.Image, ":1.2.3") {
				t.Errorf("%s: image %q", dir, s.Image)
			}
		}
	}
	for _, bad := range []string{"v1.2.3", "1.2", "1.2.3-rc.1", "1.2.3; rm -rf /", "1.2.3\nx", "x\n1.2.3", ""} {
		if _, err := runScript(t, nil, casaDir+"/set-version.sh", bad, store); err == nil {
			t.Errorf("set-version.sh accepted %q", bad)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(store, "Apps", "*", "*.tmp")); len(left) > 0 {
		t.Errorf("set-version.sh left %v behind", left)
	}
	if _, err := runScript(t, nil, casaDir+"/set-version.sh", "1.2.4", t.TempDir()); err == nil {
		t.Error("set-version.sh succeeded on a directory without apps")
	}
}
