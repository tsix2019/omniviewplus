// Package config loads the agent configuration. Precedence, highest first:
// command-line flags, OVP_* environment variables, the YAML config file.
package config

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/tsix2019/omniviewplus/internal/installtype"
)

// Config holds every agent setting from spec section 7.2.
type Config struct {
	Hub           string `yaml:"hub"`
	Token         string `yaml:"token,omitempty"`
	TokenFile     string `yaml:"token_file,omitempty"`
	EnrollToken   string `yaml:"enroll_token,omitempty"`
	Name          string `yaml:"name,omitempty"`
	StateDir      string `yaml:"state_dir"`
	Collectors    string `yaml:"collectors"`
	ProbeAllow    string `yaml:"probe_allow"`
	CAFile        string `yaml:"ca_file,omitempty"`
	PublicIPURL   string `yaml:"public_ip_url,omitempty"`
	MetricsListen string `yaml:"metrics_listen,omitempty"` // OVP_METRICS_LISTEN, --metrics-listen; empty: no local /metrics listener
	UpdateCheck   bool   `yaml:"update_check"`
	GitHubMirror  string `yaml:"github_mirror,omitempty"`
	LogLevel      string `yaml:"log_level"`

	// v0.2 collectors. Save leaves them out while they hold their defaults
	// (see marshal), so the file still loads in an older agent.
	DockerHost    string `yaml:"docker_host,omitempty"`
	Smartctl      string `yaml:"smartctl,omitempty"`
	ContainerLogs bool   `yaml:"container_logs"`

	// Opt-in service privileges, chosen with ovp-agent install --enable-docker
	// and --enable-smart and kept here so that a re-install keeps them. Both
	// make the service user root-equivalent. Only install reads them; they
	// have no flag or environment variable of their own.
	EnableDocker bool `yaml:"enable_docker,omitempty"`
	EnableSmart  bool `yaml:"enable_smart,omitempty"`
	// EnableJournal (ovp-agent install --enable-journal, P5-a) adds the
	// service user to systemd-journal, which lets it read every system log.
	// Kept like the two above; SystemLogs decides whether the hub may ask.
	EnableJournal bool `yaml:"enable_journal,omitempty"`

	// ProbeWrite lets multistep probes send POST, PUT and DELETE requests
	// and request bodies to the targets probe_allow permits. Off by
	// default: the hub then gets GET and HEAD only, so it cannot make the
	// agent write to services next to it. Left out of the file while off,
	// so the file still loads in an older agent.
	ProbeWrite bool `yaml:"probe_write,omitempty"`

	// SystemLogs (OVP_SYSTEM_LOGS) lets the hub read this host's systemd
	// journal on request. Logs may hold secrets, so it is off by default;
	// reading also needs --enable-journal (or root). Left out of the file
	// while off, so the file still loads in an older agent.
	SystemLogs bool `yaml:"system_logs,omitempty"`

	// Phase 3 (spec 2.2, 2.3). Left out of the file while empty, so the file
	// still loads in an older agent.
	StatusFile     string `yaml:"status_file,omitempty"`      // OVP_STATUS_FILE; empty: no status file
	WANPingTargets string `yaml:"wan_ping_targets,omitempty"` // OVP_WAN_PING_TARGETS; empty: DefaultWANPingTargets

	// Per-client traffic of OpenWrt routers (phase 5). Off by default: it
	// collects LAN client identifiers. Left out of the file while off or
	// empty, so the file still loads in an older agent (preflight B3).
	Clients       bool   `yaml:"clients,omitempty"`        // OVP_CLIENTS
	ClientsLeases string `yaml:"clients_leases,omitempty"` // OVP_CLIENTS_LEASES; empty: collector.DefaultLeasesFile

	// Path is the config file path in effect. It is never written to the file.
	Path string `yaml:"-"`
}

type option struct {
	env, flag, usage string
	dst              *string
}

func (c *Config) options() []option {
	return []option{
		{"OVP_HUB", "hub", "hub URL, e.g. https://mon.example.com (required)", &c.Hub},
		{"OVP_TOKEN", "token", "device token", &c.Token},
		{"OVP_TOKEN_FILE", "token-file", "read the device token from this file", &c.TokenFile},
		{"OVP_ENROLL_TOKEN", "enroll-token", "enrollment token", &c.EnrollToken},
		{"OVP_NAME", "name", "display name used at first enrollment", &c.Name},
		{"OVP_STATE_DIR", "state-dir", "directory for the state file", &c.StateDir},
		{"OVP_COLLECTORS", "collectors", "comma-separated collectors; -name disables one, e.g. all,-diskio", &c.Collectors},
		{"OVP_PROBE_ALLOW", "probe-allow", "probe targets: local, any, none, or CIDR/hostname list", &c.ProbeAllow},
		{"OVP_CA_FILE", "ca-file", "CA bundle for a hub with a private certificate (HTTPS probes trust it too)", &c.CAFile},
		{"OVP_PUBLIC_IP_URL", "public-ip-url", "URL returning this host's public IP (off when empty)", &c.PublicIPURL},
		{"OVP_METRICS_LISTEN", "metrics-listen", "listen address for a local Prometheus /metrics endpoint, e.g. 127.0.0.1:9101 (default: off)", &c.MetricsListen},
		{"OVP_GITHUB_MIRROR", "github-mirror", "GitHub download mirror prefix", &c.GitHubMirror},
		{"OVP_LOG_LEVEL", "log-level", "debug, info, warn or error", &c.LogLevel},
		{"OVP_DOCKER_HOST", "docker-host", "container runtime socket, e.g. unix:///run/podman/podman.sock", &c.DockerHost},
		{"OVP_SMARTCTL", "smartctl", "path of the smartctl executable (default: looked up in PATH)", &c.Smartctl},
		{"OVP_STATUS_FILE", "status-file", "write the agent status as JSON to this file (off when empty)", &c.StatusFile},
		{"OVP_WAN_PING_TARGETS", "wan-ping-targets", "router collector: comma-separated IPs pinged through every WAN (default " + DefaultWANPingTargets + ")", &c.WANPingTargets},
		{"OVP_CLIENTS_LEASES", "clients-leases", "dnsmasq lease file that names router clients (default /tmp/dhcp.leases)", &c.ClientsLeases},
	}
}

// boolOption is a setting that takes true or false.
type boolOption struct {
	env, flag, usage string
	def              bool // the default shown by Usage; Load sets the real default
	dst              *bool
}

func (c *Config) boolOptions() []boolOption {
	return []boolOption{
		{"OVP_UPDATE_CHECK", "update-check", "allow hub-pushed upgrades and local update checks", true, &c.UpdateCheck},
		{"OVP_CONTAINER_LOGS", "container-logs", "allow the hub to stream container logs on request", true, &c.ContainerLogs},
		{"OVP_PROBE_WRITE", "probe-write", "let multistep probes send POST, PUT and DELETE requests and request bodies", false, &c.ProbeWrite},
		{"OVP_SYSTEM_LOGS", "system-logs", "allow the hub to read this host's systemd journal on request (logs may hold sensitive data)", false, &c.SystemLogs},
		{"OVP_CLIENTS", "clients", "collect per-client traffic on an OpenWrt router through nlbwmon", false, &c.Clients},
	}
}

// DefaultDockerHost is the container runtime socket used when none is set.
const DefaultDockerHost = "unix:///var/run/docker.sock"

func winBase(programData string) string {
	if programData == "" {
		programData = `C:\ProgramData`
	}
	return programData + `\OmniViewPlus\agent`
}

func defaultPath(goos, programData string) string {
	switch goos {
	case "windows":
		return winBase(programData) + `\config.yaml`
	case "darwin", "freebsd":
		// Third-party software keeps its configuration under /usr/local/etc
		// on macOS (Homebrew convention) and FreeBSD (hier(7)).
		return "/usr/local/etc/ovp-agent/config.yaml"
	default:
		return "/etc/ovp-agent/config.yaml"
	}
}

func defaultStateDir(goos, programData string) string {
	switch goos {
	case "windows":
		return winBase(programData)
	case "darwin":
		return "/usr/local/var/ovp-agent"
	case "freebsd":
		return "/var/db/ovp-agent" // hier(7): persistent state of services
	default:
		return "/var/lib/ovp-agent"
	}
}

// DefaultPath returns the platform's default config file path.
func DefaultPath() string { return defaultPath(runtime.GOOS, os.Getenv("ProgramData")) }

// DefaultStateDir returns the platform's default state directory.
func DefaultStateDir() string { return defaultStateDir(runtime.GOOS, os.Getenv("ProgramData")) }

type flags struct {
	set        *flag.FlagSet
	values     []*string
	bools      []*bool
	configPath *string
}

func newFlags(c *Config) *flags {
	f := &flags{set: flag.NewFlagSet("ovp-agent", flag.ContinueOnError)}
	f.set.SetOutput(io.Discard)
	for _, o := range c.options() {
		f.values = append(f.values, f.set.String(o.flag, "", o.usage+" ["+o.env+"]"))
	}
	for _, o := range c.boolOptions() {
		f.bools = append(f.bools, f.set.Bool(o.flag, o.def, o.usage+" ["+o.env+"]"))
	}
	f.configPath = f.set.String("config", "", "config file path (default "+DefaultPath()+")")
	return f
}

// BoolFlags returns the names of the flags of Load that take no value, for
// callers that look through the arguments before Load does.
func BoolFlags() []string {
	var names []string
	newFlags(&Config{}).set.VisitAll(func(f *flag.Flag) {
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			names = append(names, f.Name)
		}
	})
	return names
}

// Usage prints every flag with its environment variable.
func Usage(w io.Writer) {
	f := newFlags(&Config{})
	f.set.SetOutput(w)
	f.set.PrintDefaults()
}

// Load applies defaults, then the YAML file, then environment, then flags.
func Load(args []string, getenv func(string) string) (*Config, error) {
	c := &Config{
		StateDir:      DefaultStateDir(),
		Collectors:    "all",
		ProbeAllow:    "local",
		UpdateCheck:   true,
		LogLevel:      "info",
		DockerHost:    DefaultDockerHost,
		ContainerLogs: true,
	}
	opts, bopts := c.options(), c.boolOptions()
	f := newFlags(c)
	if err := f.set.Parse(args); err != nil {
		return nil, err
	}
	if f.set.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q", f.set.Arg(0))
	}

	c.Path = *f.configPath
	explicit := c.Path != ""
	if !explicit {
		c.Path = DefaultPath()
	}
	data, err := os.ReadFile(c.Path)
	switch {
	case err == nil:
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("config file %s: %w", c.Path, err)
		}
	case explicit || !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("config file: %w", err)
	}

	for _, o := range opts {
		if v := getenv(o.env); v != "" {
			*o.dst = v
		}
	}
	for _, o := range bopts {
		if v := getenv(o.env); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, fmt.Errorf("%s: invalid boolean %q", o.env, v)
			}
			*o.dst = b
		}
	}

	set := map[string]bool{}
	f.set.Visit(func(fl *flag.Flag) { set[fl.Name] = true })
	for i, o := range opts {
		if set[o.flag] {
			*o.dst = *f.values[i]
		}
	}
	for i, o := range bopts {
		if set[o.flag] {
			*o.dst = *f.bools[i]
		}
	}

	c.Hub = strings.TrimRight(c.Hub, "/")
	return c, nil
}

// Validate checks the settings that every subcommand talking to a hub needs.
func (c *Config) Validate() error {
	if c.Hub == "" {
		return errors.New("hub address is required (--hub, OVP_HUB or `hub:` in the config file)")
	}
	// Checked first and without echoing the address: it holds a secret.
	if hubHasUserInfo(c.Hub) {
		return errors.New("hub address must not contain a user name or password: the hub authenticates the agent by its token, and the address is shown in logs and service listings")
	}
	u, err := url.Parse(c.Hub)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("hub address %q must look like https://mon.example.com", c.Hub)
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log level %q must be debug, info, warn or error", c.LogLevel)
	}
	if strings.TrimSpace(c.ProbeAllow) == "" {
		return errors.New("probe_allow must not be empty (use none to disable probes)")
	}
	if err := validateMetricsListen(c.MetricsListen); err != nil {
		return err
	}
	// The clients collector reads the lease file as root; a relative path
	// would be resolved against the service's working directory. A path
	// starting with "/" also counts on Windows, where the collector never
	// runs, so that one configuration file validates everywhere.
	if c.ClientsLeases != "" && !filepath.IsAbs(c.ClientsLeases) && !strings.HasPrefix(c.ClientsLeases, "/") {
		return fmt.Errorf("clients_leases %q must be an absolute path", c.ClientsLeases)
	}
	if err := c.validatePingTargets(); err != nil {
		return err
	}
	return nil
}

// StaticToken returns the configured device token: Token, else the trimmed
// contents of TokenFile, else "".
func (c *Config) StaticToken() (string, error) {
	if c.Token != "" {
		return c.Token, nil
	}
	if c.TokenFile == "" {
		return "", nil
	}
	b, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// Level maps LogLevel to a slog level; unknown values mean info.
func (c *Config) Level() slog.Level {
	switch c.LogLevel {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Save writes the configuration as YAML with mode 0600. Outside Windows the
// file is replaced atomically: the YAML goes to a temporary file in the same
// directory, which is synced and renamed over path, so a crash never leaves a
// half-written file and an existing file's looser mode is not kept (the file
// holds tokens). On Windows, ovp-agent install first creates the file with a
// protected DACL; a rename would replace that with the directory's inherited
// ACL, so Save writes into the existing file there.
func (c *Config) Save(path string) error {
	data, err := c.marshal()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return os.WriteFile(path, data, 0o600)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(data)
	var serr error
	if werr == nil {
		serr = tmp.Sync()
	}
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr, os.Chmod(tmpName, 0o600)); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync() // best effort: make the rename durable
		d.Close()
	}
	return nil
}

// marshal encodes c as YAML without the settings added in v0.2 that hold
// their default values. An agent rejects unknown keys, so a file written by
// this version must keep loading in an older one (after a rollback, or when
// the config is copied to another machine) unless a v0.2 setting was
// actually changed. Load supplies the defaults again.
func (c *Config) marshal() ([]byte, error) {
	var n yaml.Node
	if err := n.Encode(c); err != nil {
		return nil, err
	}
	atDefault := map[string]bool{
		"docker_host":    c.DockerHost == DefaultDockerHost,
		"container_logs": c.ContainerLogs,
	}
	if n.Kind == yaml.MappingNode {
		kept := n.Content[:0]
		for i := 0; i+1 < len(n.Content); i += 2 {
			if atDefault[n.Content[i].Value] {
				continue
			}
			kept = append(kept, n.Content[i], n.Content[i+1])
		}
		n.Content = kept
	}
	return yaml.Marshal(&n)
}

// PackageMarker is the file an OS package (the OpenWrt omniviewplus-agent)
// installs with the content "package". A variable for tests.
var PackageMarker = "/usr/share/ovp-agent/install-type"

// ExeMarker reports "package" when the Synology spk, the QNAP QPKG or
// another platform package left its marker next to the executable (decision
// P3-ac), else "binary". A variable for tests. It is set outside Windows
// only (exemarker_unix.go), so the Windows build does not carry the reader.
var ExeMarker func() string

// InstallType reports how this agent was installed: OVP_INSTALL_TYPE
// (docker, package), else the content of PackageMarker, else ExeMarker. The
// markers cover commands run from a login shell, which lacks the service's
// environment. The rule for the values lives in installtype.FromEnv.
func InstallType(getenv func(string) string) string {
	if v := getenv("OVP_INSTALL_TYPE"); strings.TrimSpace(v) != "" || runtime.GOOS == "windows" {
		return installtype.FromEnv(v)
	}
	b, _ := os.ReadFile(PackageMarker)
	if t := installtype.FromEnv(string(b)); t != installtype.Binary {
		return t
	}
	return ExeMarker()
}

// DefaultWANPingTargets are pinged through every WAN when wan_ping_targets
// is empty (phase 3 spec 2.3).
const DefaultWANPingTargets = "223.5.5.5,1.1.1.1"

// MaxWANPingTargets bounds the work of one WAN probe round.
const MaxWANPingTargets = 4

// PingTargets parses WANPingTargets: comma-separated IP literals, at most
// MaxWANPingTargets after removing duplicates. Host names are not accepted:
// resolving them would itself depend on one particular WAN.
func (c *Config) PingTargets() ([]netip.Addr, error) {
	spec := strings.TrimSpace(c.WANPingTargets)
	if spec == "" {
		spec = DefaultWANPingTargets
	}
	var out []netip.Addr
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		addr, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("wan_ping_targets: %q is not an IP address", part)
		}
		addr = addr.Unmap()
		if addr.IsUnspecified() || addr.IsMulticast() || addr.Zone() != "" {
			return nil, fmt.Errorf("wan_ping_targets: %q cannot be pinged", part)
		}
		if slices.Contains(out, addr) {
			continue
		}
		out = append(out, addr)
	}
	if len(out) == 0 {
		return nil, errors.New("wan_ping_targets: no address given")
	}
	if len(out) > MaxWANPingTargets {
		return nil, fmt.Errorf("wan_ping_targets: %d addresses, at most %d", len(out), MaxWANPingTargets)
	}
	return out, nil
}

// hubHasUserInfo reports whether the authority of hub (the part between
// "scheme://" and the path) contains "@", also when the scheme is missing.
func hubHasUserInfo(hub string) bool {
	rest := hub
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	return strings.Contains(rest, "@")
}

// HubForLog returns hub with only scheme, host and path, for log lines: user
// info, query and fragment may hold secrets and are dropped.
func HubForLog(hub string) string {
	u, err := url.Parse(hub)
	if err != nil {
		return "(unparsable hub address)"
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	return u.String()
}
