package config

import (
	"bytes"
	"errors"
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load([]string{"--config", writeFile(t, "")}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Collectors != "all" || c.ProbeAllow != "local" || !c.UpdateCheck || c.LogLevel != "info" {
		t.Errorf("unexpected defaults: %+v", c)
	}
	if c.StateDir != DefaultStateDir() {
		t.Errorf("StateDir = %q, want %q", c.StateDir, DefaultStateDir())
	}
}

func TestLoadPrecedence(t *testing.T) {
	path := writeFile(t, "hub: https://file.example\nname: from-file\ncollectors: all,-net\nupdate_check: false\n")
	c, err := Load(
		[]string{"--config", path, "--hub", "https://flag.example/"},
		env(map[string]string{"OVP_HUB": "https://env.example", "OVP_NAME": "from-env"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if c.Hub != "https://flag.example" {
		t.Errorf("Hub = %q, want flag value without trailing slash", c.Hub)
	}
	if c.Name != "from-env" {
		t.Errorf("Name = %q, want env to beat file", c.Name)
	}
	if c.Collectors != "all,-net" {
		t.Errorf("Collectors = %q, want file value", c.Collectors)
	}
	if c.UpdateCheck {
		t.Error("UpdateCheck = true, want file value false")
	}
	if c.Path != path {
		t.Errorf("Path = %q, want %q", c.Path, path)
	}
}

func TestLoadUpdateCheck(t *testing.T) {
	path := writeFile(t, "update_check: true\n")
	c, err := Load([]string{"--config", path}, env(map[string]string{"OVP_UPDATE_CHECK": "false"}))
	if err != nil || c.UpdateCheck {
		t.Fatalf("env false should win over file: %v %+v", err, c)
	}
	c, err = Load([]string{"--config", path, "--update-check=true"}, env(map[string]string{"OVP_UPDATE_CHECK": "false"}))
	if err != nil || !c.UpdateCheck {
		t.Fatalf("flag true should win over env: %v %+v", err, c)
	}
}

func TestLoadDeepSettings(t *testing.T) {
	empty := writeFile(t, "")
	c, err := Load([]string{"--config", empty}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.DockerHost != "unix:///var/run/docker.sock" || c.Smartctl != "" || !c.ContainerLogs || c.EnableDocker || c.EnableSmart ||
		c.EnableJournal || c.SystemLogs {
		t.Errorf("defaults: %+v", c)
	}
	cases := []struct {
		name string
		file string
		args []string
		env  map[string]string
		ok   func(c *Config) bool
	}{
		{"podman socket from env", "", nil, map[string]string{"OVP_DOCKER_HOST": "unix:///run/podman/podman.sock"},
			func(c *Config) bool { return c.DockerHost == "unix:///run/podman/podman.sock" }},
		{"env beats file", "docker_host: tcp://127.0.0.1:2375\n", nil, map[string]string{"OVP_DOCKER_HOST": "unix:///a.sock"},
			func(c *Config) bool { return c.DockerHost == "unix:///a.sock" }},
		{"file", "docker_host: tcp://127.0.0.1:2375\n", nil, nil,
			func(c *Config) bool { return c.DockerHost == "tcp://127.0.0.1:2375" }},
		{"flag beats env", "", []string{"--docker-host", "unix:///b.sock"}, map[string]string{"OVP_DOCKER_HOST": "unix:///a.sock"},
			func(c *Config) bool { return c.DockerHost == "unix:///b.sock" }},
		{"smartctl from env", "", nil, map[string]string{"OVP_SMARTCTL": "/usr/local/sbin/smartctl"},
			func(c *Config) bool { return c.Smartctl == "/usr/local/sbin/smartctl" }},
		{"smartctl from flag", "smartctl: /a\n", []string{"--smartctl", "/b"}, nil,
			func(c *Config) bool { return c.Smartctl == "/b" }},
		{"container logs off by env", "", nil, map[string]string{"OVP_CONTAINER_LOGS": "false"},
			func(c *Config) bool { return !c.ContainerLogs }},
		{"container logs off by file", "container_logs: false\n", nil, nil,
			func(c *Config) bool { return !c.ContainerLogs }},
		{"container logs flag beats env", "", []string{"--container-logs=true"}, map[string]string{"OVP_CONTAINER_LOGS": "false"},
			func(c *Config) bool { return c.ContainerLogs }},
		{"privileges from file", "enable_docker: true\nenable_smart: true\n", nil, nil,
			func(c *Config) bool { return c.EnableDocker && c.EnableSmart }},
		{"journal privilege from file", "enable_journal: true\n", nil, nil,
			func(c *Config) bool { return c.EnableJournal && !c.EnableDocker && !c.EnableSmart }},
		{"system logs off by default", "", nil, nil,
			func(c *Config) bool { return !c.SystemLogs }},
		{"system logs from env", "", nil, map[string]string{"OVP_SYSTEM_LOGS": "true"},
			func(c *Config) bool { return c.SystemLogs }},
		{"system logs from file", "system_logs: true\n", nil, nil,
			func(c *Config) bool { return c.SystemLogs }},
		{"system logs env beats file", "system_logs: true\n", nil, map[string]string{"OVP_SYSTEM_LOGS": "false"},
			func(c *Config) bool { return !c.SystemLogs }},
		{"system logs flag", "", []string{"--system-logs"}, nil,
			func(c *Config) bool { return c.SystemLogs }},
		{"system logs flag beats env", "", []string{"--system-logs"}, map[string]string{"OVP_SYSTEM_LOGS": "false"},
			func(c *Config) bool { return c.SystemLogs }},
		{"system logs flag false beats env", "", []string{"--system-logs=false"}, map[string]string{"OVP_SYSTEM_LOGS": "true"},
			func(c *Config) bool { return !c.SystemLogs }},
		{"probe writes off by default", "", nil, nil,
			func(c *Config) bool { return !c.ProbeWrite }},
		{"probe writes from file", "probe_write: true\n", nil, nil,
			func(c *Config) bool { return c.ProbeWrite }},
		{"probe writes from env", "", nil, map[string]string{"OVP_PROBE_WRITE": "true"},
			func(c *Config) bool { return c.ProbeWrite }},
		{"probe writes flag", "", []string{"--probe-write"}, nil,
			func(c *Config) bool { return c.ProbeWrite }},
		{"probe writes flag beats env", "", []string{"--probe-write=false"}, map[string]string{"OVP_PROBE_WRITE": "true"},
			func(c *Config) bool { return !c.ProbeWrite }},
	}
	for _, tc := range cases {
		c, err := Load(append([]string{"--config", writeFile(t, tc.file)}, tc.args...), env(tc.env))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if !tc.ok(c) {
			t.Errorf("%s: got %+v", tc.name, c)
		}
	}
}

func TestLoadAllEnvKeys(t *testing.T) {
	e := map[string]string{
		"OVP_HUB": "https://h", "OVP_TOKEN": "t", "OVP_TOKEN_FILE": "tf", "OVP_ENROLL_TOKEN": "e",
		"OVP_NAME": "n", "OVP_STATE_DIR": "sd", "OVP_COLLECTORS": "host", "OVP_PROBE_ALLOW": "any",
		"OVP_CA_FILE": "ca", "OVP_PUBLIC_IP_URL": "https://ip", "OVP_GITHUB_MIRROR": "https://m",
		"OVP_LOG_LEVEL": "debug", "OVP_DOCKER_HOST": "unix:///d.sock", "OVP_SMARTCTL": "/sbin/smartctl",
		"OVP_CONTAINER_LOGS": "false", "OVP_PROBE_WRITE": "true", "OVP_SYSTEM_LOGS": "true",
		"OVP_STATUS_FILE": "/run/s.json", "OVP_WAN_PING_TARGETS": "9.9.9.9",
	}
	c, err := Load([]string{"--config", writeFile(t, "")}, env(e))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Hub: "https://h", Token: "t", TokenFile: "tf", EnrollToken: "e", Name: "n", StateDir: "sd",
		Collectors: "host", ProbeAllow: "any", CAFile: "ca", PublicIPURL: "https://ip",
		UpdateCheck: true, GitHubMirror: "https://m", LogLevel: "debug", Path: c.Path,
		DockerHost: "unix:///d.sock", Smartctl: "/sbin/smartctl", ContainerLogs: false, ProbeWrite: true,
		StatusFile: "/run/s.json", WANPingTargets: "9.9.9.9", SystemLogs: true,
	}
	if *c != want {
		t.Errorf("got %+v\nwant %+v", *c, want)
	}
}

func TestLoadErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yaml")
	cases := map[string]struct {
		args []string
		env  map[string]string
	}{
		"explicit file missing": {args: []string{"--config", missing}},
		"unknown file key":      {args: []string{"--config", writeFile(t, "hubb: x\n")}},
		"bad bool env":          {args: []string{"--config", writeFile(t, "")}, env: map[string]string{"OVP_UPDATE_CHECK": "maybe"}},
		"bad container logs":    {args: []string{"--config", writeFile(t, "")}, env: map[string]string{"OVP_CONTAINER_LOGS": "maybe"}},
		"bad probe write":       {args: []string{"--config", writeFile(t, "")}, env: map[string]string{"OVP_PROBE_WRITE": "maybe"}},
		"bad system logs":       {args: []string{"--config", writeFile(t, "")}, env: map[string]string{"OVP_SYSTEM_LOGS": "maybe"}},
		"bad enable_docker":     {args: []string{"--config", writeFile(t, "enable_docker: maybe\n")}},
		"no enable-docker flag": {args: []string{"--config", writeFile(t, ""), "--enable-docker"}},
		"stray argument":        {args: []string{"--config", writeFile(t, ""), "extra"}},
		"unknown flag":          {args: []string{"--nope"}},
	}
	for name, tc := range cases {
		if _, err := Load(tc.args, env(tc.env)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := Load([]string{"-h"}, env(nil)); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h: err = %v, want flag.ErrHelp", err)
	}
}

func TestValidate(t *testing.T) {
	ok := Config{Hub: "https://mon.example.com", LogLevel: "info", ProbeAllow: "local"}
	if err := ok.Validate(); err != nil {
		t.Errorf("valid config rejected: %v", err)
	}
	bad := []Config{
		{Hub: "", LogLevel: "info", ProbeAllow: "local"},
		{Hub: "mon.example.com", LogLevel: "info", ProbeAllow: "local"},
		{Hub: "ftp://mon.example.com", LogLevel: "info", ProbeAllow: "local"},
		{Hub: "https://mon.example.com", LogLevel: "loud", ProbeAllow: "local"},
		{Hub: "https://mon.example.com", LogLevel: "info", ProbeAllow: ""},
	}
	for i, c := range bad {
		if err := c.Validate(); err == nil {
			t.Errorf("case %d: expected an error for %+v", i, c)
		}
	}
}

// A hub address with user info would reach logs and the service manager's
// environment; the hub authenticates agents by token only (P3-r).
func TestValidateRejectsHubUserInfo(t *testing.T) {
	for _, hub := range []string{
		"https://user:s3cret@mon.example.com",
		"https://user@mon.example.com",
		"http://:s3cret@mon.example.com:8080/base",
		"user:s3cret@mon.example.com", // no scheme: the generic error would echo it
	} {
		c := Config{Hub: hub, LogLevel: "info", ProbeAllow: "local"}
		err := c.Validate()
		if err == nil {
			t.Errorf("%s: accepted", hub)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, "user name or password") || strings.Contains(msg, "s3cret") ||
			strings.Contains(msg, "user@") || strings.Contains(msg, "example.com") {
			t.Errorf("%s: error %q must explain the reason without echoing the address", hub, msg)
		}
	}
	// An "@" in the path is not user info.
	ok := Config{Hub: "https://mon.example.com/a@b", LogLevel: "info", ProbeAllow: "local"}
	if err := ok.Validate(); err != nil {
		t.Errorf("@ in the path rejected: %v", err)
	}
}

func TestStaticToken(t *testing.T) {
	c := Config{Token: "ovp_dev_inline", TokenFile: "ignored"}
	if tok, err := c.StaticToken(); err != nil || tok != "ovp_dev_inline" {
		t.Errorf("inline: %q %v", tok, err)
	}
	p := filepath.Join(t.TempDir(), "token")
	os.WriteFile(p, []byte("  ovp_dev_file\n"), 0o600)
	c = Config{TokenFile: p}
	if tok, err := c.StaticToken(); err != nil || tok != "ovp_dev_file" {
		t.Errorf("file: %q %v", tok, err)
	}
	c = Config{TokenFile: p + ".missing"}
	if _, err := c.StaticToken(); err == nil {
		t.Error("missing token file should be an error")
	}
	c = Config{}
	if tok, err := c.StaticToken(); err != nil || tok != "" {
		t.Errorf("empty: %q %v", tok, err)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.yaml")
	in := Config{Hub: "https://h", Token: "ovp_dev_x", StateDir: "/s", Collectors: "all", ProbeAllow: "local", LogLevel: "warn",
		DockerHost: "unix:///d.sock", EnableDocker: true, EnableSmart: true, ProbeWrite: true,
		EnableJournal: true, SystemLogs: true}
	if err := in.Save(path); err != nil {
		t.Fatal(err)
	}
	out, err := Load([]string{"--config", path}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	in.Path = path
	if *out != in {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", *out, in)
	}
}

func TestDefaultPaths(t *testing.T) {
	if got := defaultPath("linux", ""); got != "/etc/ovp-agent/config.yaml" {
		t.Error(got)
	}
	if got := defaultPath("darwin", ""); got != "/usr/local/etc/ovp-agent/config.yaml" {
		t.Error(got)
	}
	if got := defaultPath("windows", `D:\PD`); got != `D:\PD\OmniViewPlus\agent\config.yaml` {
		t.Error(got)
	}
	if got := defaultStateDir("linux", ""); got != "/var/lib/ovp-agent" {
		t.Error(got)
	}
	if got := defaultStateDir("windows", ""); got != `C:\ProgramData\OmniViewPlus\agent` {
		t.Error(got)
	}
}

func TestLevelAndInstallType(t *testing.T) {
	if (&Config{LogLevel: "debug"}).Level() != slog.LevelDebug || (&Config{LogLevel: "error"}).Level() != slog.LevelError {
		t.Error("Level mapping is wrong")
	}
	if InstallType(env(nil)) != "binary" {
		t.Error("default install type should be binary")
	}
	if InstallType(env(map[string]string{"OVP_INSTALL_TYPE": "docker"})) != "docker" {
		t.Error("OVP_INSTALL_TYPE should win")
	}
}

// An SSH shell on OpenWrt lacks the procd instance's OVP_INSTALL_TYPE; the
// package's marker file says "package" there (p3-01 preflight B6).
func TestInstallTypeFromPackageMarker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the marker is only read outside Windows")
	}
	marker := filepath.Join(t.TempDir(), "install-type")
	orig := PackageMarker
	PackageMarker = marker
	t.Cleanup(func() { PackageMarker = orig })

	if got := InstallType(env(nil)); got != "binary" {
		t.Errorf("without marker: %q, want binary", got)
	}
	if err := os.WriteFile(marker, []byte("package\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := InstallType(env(nil)); got != "package" {
		t.Errorf("with marker: %q, want package", got)
	}
	if got := InstallType(env(map[string]string{"OVP_INSTALL_TYPE": "docker"})); got != "docker" {
		t.Errorf("OVP_INSTALL_TYPE must win over the marker: %q", got)
	}
	if err := os.WriteFile(marker, []byte("something else\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := InstallType(env(nil)); got != "binary" {
		t.Errorf("unknown marker content: %q, want binary", got)
	}
}

// A shell on a NAS lacks the spk's or QPKG's OVP_INSTALL_TYPE; the marker
// the package installs next to the executable says "package" there (P3-ac).
func TestInstallTypeFromExecutableMarker(t *testing.T) {
	origPkg, origExe := PackageMarker, ExeMarker
	t.Cleanup(func() { PackageMarker, ExeMarker = origPkg, origExe })
	PackageMarker = filepath.Join(t.TempDir(), "absent")
	marked := false
	ExeMarker = func() string {
		if marked {
			return "package"
		}
		return "binary"
	}

	if got := InstallType(env(nil)); got != "binary" {
		t.Errorf("without marker: %q, want binary", got)
	}
	marked = true
	want := "package"
	if runtime.GOOS == "windows" {
		want = "binary" // no platform package installs it there
	}
	if got := InstallType(env(nil)); got != want {
		t.Errorf("with marker: %q, want %s", got, want)
	}
	if got := InstallType(env(map[string]string{"OVP_INSTALL_TYPE": "docker"})); got != "docker" {
		t.Errorf("OVP_INSTALL_TYPE must win over the marker: %q", got)
	}
}

func TestSaveReplacesTheFileWithMode0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows: ovp-agent install creates the file with its DACL first and Save writes into it")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	// A pre-existing world-readable file (procd and launchd installs do not
	// chmod afterwards), hard-linked elsewhere: Save must not write in place.
	if err := os.WriteFile(path, []byte("hub: https://old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other")
	if err := os.Link(path, other); err != nil {
		t.Fatal(err)
	}
	c := Config{Hub: "https://h", Token: "ovp_dev_secret"}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if m := fi.Mode().Perm(); m != 0o600 {
		t.Errorf("mode = %o, want 600", m)
	}
	if b, _ := os.ReadFile(other); string(b) != "hub: https://old\n" {
		t.Errorf("Save wrote through the existing file (its other link now holds %q); want a new file renamed into place", b)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "ovp_dev_secret") {
		t.Errorf("saved file = %q", b)
	}
}

func TestSaveLeavesNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	for range 2 {
		if err := (&Config{Hub: "https://h"}).Save(path); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.yaml" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("directory holds %v, want only config.yaml", names)
	}
}

// BoolFlags names exactly the flags that Load accepts without a value.
func TestBoolFlags(t *testing.T) {
	bools := map[string]bool{}
	for _, name := range BoolFlags() {
		bools[name] = true
	}
	path := writeFile(t, "")
	seen := 0
	newFlags(&Config{}).set.VisitAll(func(f *flag.Flag) {
		seen++
		_, err := Load([]string{"--config", path, "--" + f.Name}, env(nil))
		if (err == nil) != bools[f.Name] {
			t.Errorf("--%s without a value: err = %v, but BoolFlags lists it: %v", f.Name, err, bools[f.Name])
		}
	})
	if seen == 0 || !bools["update-check"] || !bools["container-logs"] {
		t.Errorf("visited %d flags, BoolFlags() = %q", seen, BoolFlags())
	}
}

// A configuration saved with the v0.2 settings at their defaults must still
// load in a phase 1 agent, which rejects unknown keys.
func TestSaveOmitsDefaultV02Settings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	c, err := Load([]string{"--config", writeFile(t, "hub: https://h\n")}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"docker_host", "container_logs", "smartctl", "enable_docker", "enable_smart", "probe_write", "enable_journal", "system_logs"} {
		if strings.Contains(string(data), key) {
			t.Errorf("saved file names %s at its default:\n%s", key, data)
		}
	}
	// The keys of phase 1 (agent/config at v0.1).
	var v01 struct {
		Hub          string `yaml:"hub"`
		Token        string `yaml:"token,omitempty"`
		TokenFile    string `yaml:"token_file,omitempty"`
		EnrollToken  string `yaml:"enroll_token,omitempty"`
		Name         string `yaml:"name,omitempty"`
		StateDir     string `yaml:"state_dir"`
		Collectors   string `yaml:"collectors"`
		ProbeAllow   string `yaml:"probe_allow"`
		CAFile       string `yaml:"ca_file,omitempty"`
		PublicIPURL  string `yaml:"public_ip_url,omitempty"`
		UpdateCheck  bool   `yaml:"update_check"`
		GitHubMirror string `yaml:"github_mirror,omitempty"`
		LogLevel     string `yaml:"log_level"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&v01); err != nil {
		t.Errorf("a phase 1 agent cannot read the saved file: %v\n%s", err, data)
	}
	back, err := Load([]string{"--config", path}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if back.DockerHost != DefaultDockerHost || !back.ContainerLogs {
		t.Errorf("defaults did not load back: %+v", back)
	}

	// Values other than the defaults are written and read back.
	c.DockerHost, c.ContainerLogs = "unix:///run/podman/podman.sock", false
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	back, err = Load([]string{"--config", path}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if back.DockerHost != "unix:///run/podman/podman.sock" || back.ContainerLogs {
		t.Errorf("non-default values lost: %+v", back)
	}
}

// The hub address in log lines keeps scheme, host and path only.
func TestHubForLog(t *testing.T) {
	for in, want := range map[string]string{
		"https://mon.example.com":                   "https://mon.example.com",
		"https://mon.example.com/ovp/?key=s3cret#x": "https://mon.example.com/ovp/",
		"https://u:s3cret@mon.example.com":          "https://mon.example.com",
		"%zz":                                       "(unparsable hub address)",
	} {
		if got := HubForLog(in); got != want {
			t.Errorf("HubForLog(%q) = %q, want %q", in, got, want)
		}
	}
}
