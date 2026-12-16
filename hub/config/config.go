// Package config loads the hub configuration from flags, environment
// variables and a YAML file, in that order of precedence.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/probe"
)

type Retention struct{ Raw, M1, H1, Alerts, Audit, Clients time.Duration }

type Backup struct {
	Dir      string
	Interval time.Duration // 0 disables scheduled backups
	Keep     int
	S3       S3Config // backup.s3.* / OVP_BACKUP_S3_*; off while Endpoint and Bucket are empty
}

type Update struct {
	Check        bool
	GitHubMirror string
}

type Config struct {
	Listen         string
	DataDir        string
	PublicURL      string
	TLSCert        string
	TLSKey         string
	TrustedProxies []netip.Prefix
	ReportInterval time.Duration
	Retention      Retention
	MinFreeMB      int
	Backup         Backup
	MasterKey      string
	Update         Update
	HubProbeAllow  string // allowlist for probes the hub runs itself; same syntax as the agent's probe allowlist
	ProbeWrite     bool   // hub-run multistep probes may use write methods, bodies and extract (decision D12)
	S3AllowHTTP    bool   // accept a plain http S3 endpoint on a non-loopback host (decision D27)
	LogLevel       string
	ConfigFile     string
}

// key describes one setting and where it can come from.
type key struct {
	file  string // YAML key, dotted for nested maps; "" = not allowed in the file
	env   string
	flag  string // "" = no command-line flag
	usage string
	set   func(c *Config, v string) error
}

func setString(p func(*Config) *string) func(*Config, string) error {
	return func(c *Config, v string) error { *p(c) = v; return nil }
}

func setDuration(p func(*Config) *time.Duration) func(*Config, string) error {
	return func(c *Config, v string) error {
		d, err := time.ParseDuration(v)
		if err != nil {
			return err
		}
		*p(c) = d
		return nil
	}
}

func setInt(p func(*Config) *int) func(*Config, string) error {
	return func(c *Config, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return err
		}
		*p(c) = n
		return nil
	}
}

func setBool(p func(*Config) *bool) func(*Config, string) error {
	return func(c *Config, v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return err
		}
		*p(c) = b
		return nil
	}
}

func setProxies(c *Config, v string) error {
	c.TrustedProxies = nil
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			if p.Addr().Is4In6() {
				// IPv4-mapped prefixes are stored as plain IPv4 so they match
				// the unmapped peer addresses ClientIP compares against.
				if p.Bits() < 96 {
					return fmt.Errorf("IPv4-mapped prefix %q must be at least /96", part)
				}
				p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
			}
			c.TrustedProxies = append(c.TrustedProxies, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return fmt.Errorf("invalid CIDR or IP %q", part)
		}
		a = a.Unmap()
		c.TrustedProxies = append(c.TrustedProxies, netip.PrefixFrom(a, a.BitLen()))
	}
	return nil
}

func setProbeAllow(c *Config, v string) error {
	if _, err := probe.ParseAllowlist(v); err != nil {
		return err
	}
	c.HubProbeAllow = v
	return nil
}

var keys = []key{
	{"listen", "OVP_LISTEN", "listen", "listen address (default :4399)", setString(func(c *Config) *string { return &c.Listen })},
	{"data_dir", "OVP_DATA_DIR", "data-dir", "data directory", setString(func(c *Config) *string { return &c.DataDir })},
	{"public_url", "OVP_PUBLIC_URL", "public-url", "external URL used in install commands and notification links", setString(func(c *Config) *string { return &c.PublicURL })},
	{"tls_cert", "OVP_TLS_CERT", "tls-cert", "TLS certificate file", setString(func(c *Config) *string { return &c.TLSCert })},
	{"tls_key", "OVP_TLS_KEY", "tls-key", "TLS private key file", setString(func(c *Config) *string { return &c.TLSKey })},
	{"trusted_proxies", "OVP_TRUSTED_PROXIES", "trusted-proxies", "comma-separated CIDRs whose X-Forwarded-* headers are trusted", setProxies},
	{"report_interval", "OVP_REPORT_INTERVAL", "report-interval", "base agent report interval, 5s-300s (default 30s)", setDuration(func(c *Config) *time.Duration { return &c.ReportInterval })},
	{"retention.raw", "OVP_RETENTION_RAW", "retention-raw", "retention of raw samples (default 24h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Raw })},
	{"retention.m1", "OVP_RETENTION_1M", "retention-1m", "retention of 1-minute samples (default 168h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.M1 })},
	{"retention.h1", "OVP_RETENTION_1H", "retention-1h", "retention of 1-hour samples (default 8760h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.H1 })},
	{"retention.alerts", "OVP_RETENTION_ALERTS", "retention-alerts", "retention of resolved alerts (default 2160h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Alerts })},
	{"retention.audit", "OVP_RETENTION_AUDIT", "retention-audit", "retention of the audit log (default 4320h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Audit })},
	{"retention.clients", "OVP_RETENTION_CLIENTS", "retention-clients", "retention of per-client router traffic (default 720h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Clients })},
	{"min_free_mb", "OVP_MIN_FREE_MB", "min-free-mb", "pause sample writes below this much free disk space (default 200)", setInt(func(c *Config) *int { return &c.MinFreeMB })},
	{"backup.dir", "OVP_BACKUP_DIR", "backup-dir", "backup directory (default <data_dir>/backups)", setString(func(c *Config) *string { return &c.Backup.Dir })},
	{"backup.interval", "OVP_BACKUP_INTERVAL", "backup-interval", "scheduled backup interval, 0 disables (default 24h)", setDuration(func(c *Config) *time.Duration { return &c.Backup.Interval })},
	{"backup.keep", "OVP_BACKUP_KEEP", "backup-keep", "number of backups to keep (default 7)", setInt(func(c *Config) *int { return &c.Backup.Keep })},
	{"backup.s3.endpoint", "OVP_BACKUP_S3_ENDPOINT", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Endpoint })},
	{"backup.s3.region", "OVP_BACKUP_S3_REGION", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Region })},
	{"backup.s3.bucket", "OVP_BACKUP_S3_BUCKET", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Bucket })},
	{"backup.s3.prefix", "OVP_BACKUP_S3_PREFIX", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Prefix })},
	{"backup.s3.access_key", "OVP_BACKUP_S3_ACCESS_KEY", "", "", setString(func(c *Config) *string { return &c.Backup.S3.AccessKey })},
	{"backup.s3.secret_key", "OVP_BACKUP_S3_SECRET_KEY", "", "", setString(func(c *Config) *string { return &c.Backup.S3.SecretKey })},
	{"backup.s3.keep", "OVP_BACKUP_S3_KEEP", "", "", setInt(func(c *Config) *int { return &c.Backup.S3.Keep })},
	{"s3_allow_http", "OVP_S3_ALLOW_HTTP", "s3-allow-http", "allow a plain http S3 backup endpoint on a non-loopback host; the backup then travels unencrypted (default false)", setBool(func(c *Config) *bool { return &c.S3AllowHTTP })},
	{"", "OVP_MASTER_KEY", "", "", setString(func(c *Config) *string { return &c.MasterKey })},
	{"update.check", "OVP_UPDATE_CHECK", "update-check", "check GitHub for new releases (default true)", setBool(func(c *Config) *bool { return &c.Update.Check })},
	{"update.github_mirror", "OVP_GITHUB_MIRROR", "github-mirror", "GitHub download mirror prefix", setString(func(c *Config) *string { return &c.Update.GitHubMirror })},
	{"hub_probe_allow", "OVP_HUB_PROBE_ALLOW", "hub-probe-allow", "targets the hub may probe itself: any, local, none or a list of CIDRs and host names (default any; any never covers 169.254.0.0/16 and fd00:ec2::/64)", setProbeAllow},
	{"probe_write", "OVP_HUB_PROBE_WRITE", "probe-write", "let hub-run multistep probes send POST, PUT and DELETE, request bodies and extracted values (default false)", setBool(func(c *Config) *bool { return &c.ProbeWrite })},
	{"log_level", "OVP_LOG_LEVEL", "log-level", "debug, info, warn or error (default info)", setString(func(c *Config) *string { return &c.LogLevel })},
}

func defaultDataDir(getenv func(string) string) string {
	if installtype.FromEnv(getenv("OVP_INSTALL_TYPE")) == installtype.Docker {
		return "/data"
	}
	switch runtime.GOOS {
	case "windows":
		pd := getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "OmniViewPlus", "hub")
	case "darwin":
		return "/usr/local/var/ovp-hub"
	default:
		return "/var/lib/ovp-hub"
	}
}

func defaults(getenv func(string) string) *Config {
	return &Config{
		Listen:         ":4399",
		DataDir:        defaultDataDir(getenv),
		ReportInterval: 30 * time.Second,
		Retention: Retention{
			Raw: 24 * time.Hour, M1: 168 * time.Hour, H1: 8760 * time.Hour,
			Alerts: 2160 * time.Hour, Audit: 4320 * time.Hour, Clients: 720 * time.Hour,
		},
		MinFreeMB:     200,
		Backup:        Backup{Interval: 24 * time.Hour, Keep: 7},
		Update:        Update{Check: true},
		HubProbeAllow: "any",
		LogLevel:      "info",
	}
}

// Load parses args (without the subcommand name) and returns the effective
// configuration plus the remaining positional arguments.
func Load(args []string, getenv func(string) string) (*Config, []string, error) {
	fl := flag.NewFlagSet("ovp-hub", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	configPath := fl.String("config", "", "config file (default <data_dir>/config.yaml)")
	flagVals := map[string]*string{}
	for _, k := range keys {
		if k.flag != "" {
			flagVals[k.flag] = fl.String(k.flag, "", k.usage)
		}
	}
	if err := fl.Parse(args); err != nil {
		return nil, nil, err
	}
	flagSet := map[string]bool{}
	fl.Visit(func(f *flag.Flag) { flagSet[f.Name] = true })

	c := defaults(getenv)

	// The data directory decides where the default config file lives, so it
	// is resolved from env and flags before the file is read.
	if v := getenv("OVP_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if flagSet["data-dir"] {
		c.DataDir = *flagVals["data-dir"]
	}
	explicit := *configPath != ""
	c.ConfigFile = *configPath
	if !explicit {
		c.ConfigFile = filepath.Join(c.DataDir, "config.yaml")
	}
	fileVals, err := readFile(c.ConfigFile, explicit)
	if err != nil {
		return nil, nil, fmt.Errorf("config: %s: %w", c.ConfigFile, err)
	}

	known := map[string]bool{}
	for _, k := range keys {
		if k.file != "" {
			known[k.file] = true
			if v, ok := fileVals[k.file]; ok && v != "" {
				if err := k.set(c, v); err != nil {
					return nil, nil, fmt.Errorf("config: %s: key %s: %w", c.ConfigFile, k.file, err)
				}
			}
		}
		if v := getenv(k.env); v != "" {
			if err := k.set(c, v); err != nil {
				return nil, nil, fmt.Errorf("config: %s: %w", k.env, err)
			}
		}
		if k.flag != "" && flagSet[k.flag] {
			if err := k.set(c, *flagVals[k.flag]); err != nil {
				return nil, nil, fmt.Errorf("config: --%s: %w", k.flag, err)
			}
		}
	}
	var unknown []string
	for name := range fileVals {
		if !known[name] {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, nil, fmt.Errorf("config: %s: unknown keys: %s", c.ConfigFile, strings.Join(unknown, ", "))
	}

	if err := c.Backup.S3.ApplyEnv(getenv); err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	if err := c.validate(); err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	return c, fl.Args(), nil
}

// readFile returns the YAML file flattened to dotted keys with string values.
func readFile(path string, mustExist bool) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && !mustExist {
			return nil, nil
		}
		return nil, err
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := map[string]string{}
	flatten("", raw, out)
	return out, nil
}

func flatten(prefix string, m map[string]any, out map[string]string) {
	for k, v := range m {
		name := prefix + k
		switch t := v.(type) {
		case map[string]any:
			flatten(name+".", t, out)
		case []any:
			parts := make([]string, len(t))
			for i, e := range t {
				parts[i] = fmt.Sprint(e)
			}
			out[name] = strings.Join(parts, ",")
		case nil:
			out[name] = ""
		default:
			out[name] = fmt.Sprint(t)
		}
	}
}

func (c *Config) validate() error {
	if c.Listen == "" {
		return errors.New("listen must not be empty")
	}
	if c.DataDir == "" {
		return errors.New("data_dir must not be empty")
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return fmt.Errorf("data_dir: %w", err)
	}
	c.DataDir = abs
	if c.Backup.Dir == "" {
		c.Backup.Dir = filepath.Join(c.DataDir, "backups")
	}
	if c.PublicURL != "" {
		pu, err := normalizePublicURL(c.PublicURL)
		if err != nil {
			return err
		}
		c.PublicURL = pu
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return errors.New("tls_cert and tls_key must be set together")
	}
	if c.ReportInterval < 5*time.Second || c.ReportInterval > 300*time.Second {
		return fmt.Errorf("report_interval %s out of range 5s-300s", c.ReportInterval)
	}
	// Range queries up to 2h read raw samples and up to 48h read 1-minute
	// samples, so the tiers must be kept at least that long.
	if c.Retention.Raw < 2*time.Hour {
		return errors.New("retention.raw must be at least 2h")
	}
	if c.Retention.M1 < 48*time.Hour {
		return errors.New("retention.m1 must be at least 48h")
	}
	if c.Retention.H1 < c.Retention.M1 {
		return errors.New("retention.h1 must not be shorter than retention.m1")
	}
	if c.Retention.Alerts <= 0 || c.Retention.Audit <= 0 {
		return errors.New("retention.alerts and retention.audit must be positive")
	}
	if c.Retention.Clients < time.Hour {
		return errors.New("retention.clients must be at least 1h")
	}
	if c.MinFreeMB < 0 {
		return errors.New("min_free_mb must not be negative")
	}
	if c.Backup.Interval < 0 {
		return errors.New("backup.interval must not be negative")
	}
	if c.Backup.Keep < 1 {
		return errors.New("backup.keep must be at least 1")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log_level %q must be debug, info, warn or error", c.LogLevel)
	}
	return nil
}

// DBPath is the SQLite database file.
func (c *Config) DBPath() string { return filepath.Join(c.DataDir, "ovp.db") }

func (c *Config) SlogLevel() slog.Level {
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

// FlagUsage lists every command-line flag with its environment variable.
func FlagUsage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "  --%-18s %s\n", "config", "config file (default <data_dir>/config.yaml)")
	for _, k := range keys {
		if k.flag == "" {
			continue
		}
		fmt.Fprintf(&b, "  --%-18s %s [%s]\n", k.flag, k.usage, k.env)
	}
	return b.String()
}

// normalizePublicURL validates an http(s) base URL and returns it rebuilt from
// its parsed parts: lowercase scheme and host, no trailing slash. A path is
// allowed for reverse proxies that serve the hub under a sub-path.
func normalizePublicURL(raw string) (string, error) {
	bad := fmt.Errorf("public_url %q must be an http(s) URL with a host and no credentials, query or fragment", raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" ||
		u.Fragment != "" || strings.Contains(raw, "#") {
		return "", bad
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", bad
	}
	return scheme + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.EscapedPath(), "/"), nil
}
