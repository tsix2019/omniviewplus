package config

import (
	"errors"
	"flag"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	dir := t.TempDir()
	c, rest, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 0 {
		t.Fatalf("rest = %v", rest)
	}
	if c.Listen != ":4399" || c.DataDir != dir || c.LogLevel != "info" {
		t.Fatalf("unexpected basics: %+v", c)
	}
	if c.ReportInterval != 30*time.Second {
		t.Fatalf("ReportInterval = %v", c.ReportInterval)
	}
	want := Retention{Raw: 24 * time.Hour, M1: 168 * time.Hour, H1: 8760 * time.Hour, Alerts: 2160 * time.Hour, Audit: 4320 * time.Hour, Clients: 720 * time.Hour}
	if c.Retention != want {
		t.Fatalf("Retention = %+v", c.Retention)
	}
	if c.MinFreeMB != 200 {
		t.Fatalf("MinFreeMB = %d", c.MinFreeMB)
	}
	if c.Backup.Dir != filepath.Join(dir, "backups") || c.Backup.Interval != 24*time.Hour || c.Backup.Keep != 7 {
		t.Fatalf("Backup = %+v", c.Backup)
	}
	if !c.Update.Check || c.Update.GitHubMirror != "" {
		t.Fatalf("Update = %+v", c.Update)
	}
	if c.DBPath() != filepath.Join(dir, "ovp.db") {
		t.Fatalf("DBPath = %s", c.DBPath())
	}
	if c.ConfigFile != filepath.Join(dir, "config.yaml") {
		t.Fatalf("ConfigFile = %s", c.ConfigFile)
	}
}

func TestPrecedenceFlagEnvFile(t *testing.T) {
	dir := t.TempDir()
	yaml := `listen: ":1111"
report_interval: 10s
min_free_mb: 50
retention:
  raw: 48h
backup:
  keep: 3
  interval: 0
update:
  check: false
  github_mirror: https://mirror.example
trusted_proxies:
  - 10.0.0.0/8
  - 192.168.1.1
`
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load([]string{"--listen", ":3333"}, env(map[string]string{
		"OVP_DATA_DIR":        dir,
		"OVP_LISTEN":          ":2222",
		"OVP_REPORT_INTERVAL": "20s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":3333" {
		t.Errorf("flag must win: Listen = %s", c.Listen)
	}
	if c.ReportInterval != 20*time.Second {
		t.Errorf("env must beat file: ReportInterval = %v", c.ReportInterval)
	}
	if c.MinFreeMB != 50 || c.Retention.Raw != 48*time.Hour || c.Backup.Keep != 3 || c.Backup.Interval != 0 {
		t.Errorf("file values not applied: %+v", c)
	}
	if c.Update.Check || c.Update.GitHubMirror != "https://mirror.example" {
		t.Errorf("Update = %+v", c.Update)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.168.1.1/32")}
	if len(c.TrustedProxies) != 2 || c.TrustedProxies[0] != want[0] || c.TrustedProxies[1] != want[1] {
		t.Errorf("TrustedProxies = %v", c.TrustedProxies)
	}
}

func TestExplicitConfigMustExist(t *testing.T) {
	dir := t.TempDir()
	_, _, err := Load([]string{"--config", filepath.Join(dir, "missing.yaml")}, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err == nil {
		t.Fatal("want error for missing explicit config file")
	}
}

func TestUnknownFileKeyRejected(t *testing.T) {
	dir := t.TempDir()
	for _, body := range []string{"listn: ':1'\n", "master_key: abc\n"} {
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir})); err == nil {
			t.Errorf("want error for config %q", body)
		}
	}
}

func TestValidation(t *testing.T) {
	dir := t.TempDir()
	bad := []map[string]string{
		{"OVP_REPORT_INTERVAL": "1s"},
		{"OVP_REPORT_INTERVAL": "301s"},
		{"OVP_RETENTION_RAW": "1h"},
		{"OVP_RETENTION_1M": "24h"},
		{"OVP_RETENTION_1H": "24h"},
		{"OVP_TLS_CERT": "cert.pem"},
		{"OVP_LOG_LEVEL": "loud"},
		{"OVP_BACKUP_KEEP": "0"},
		{"OVP_MIN_FREE_MB": "-1"},
		{"OVP_PUBLIC_URL": "ftp://example.com"},
		{"OVP_TRUSTED_PROXIES": "nope"},
		{"OVP_UPDATE_CHECK": "maybe"},
	}
	for _, m := range bad {
		m["OVP_DATA_DIR"] = dir
		if _, _, err := Load(nil, env(m)); err == nil {
			t.Errorf("want error for %v", m)
		}
	}
}

func TestMasterKeyAndPublicURL(t *testing.T) {
	dir := t.TempDir()
	c, _, err := Load(nil, env(map[string]string{
		"OVP_DATA_DIR": dir, "OVP_MASTER_KEY": "abc", "OVP_PUBLIC_URL": "https://mon.example.com/",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.MasterKey != "abc" || c.PublicURL != "https://mon.example.com" {
		t.Fatalf("got %+v", c)
	}
}

func TestPositionalArgsAndHelp(t *testing.T) {
	dir := t.TempDir()
	_, rest, err := Load([]string{"--data-dir", dir, "out.db"}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || rest[0] != "out.db" {
		t.Fatalf("rest = %v", rest)
	}
	if _, _, err := Load([]string{"-h"}, env(nil)); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("err = %v, want flag.ErrHelp", err)
	}
	if FlagUsage() == "" {
		t.Fatal("FlagUsage is empty")
	}
}

func TestDockerDefaultDataDir(t *testing.T) {
	c, _, err := Load(nil, env(map[string]string{"OVP_INSTALL_TYPE": "docker"}))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs("/data")
	if c.DataDir != want {
		t.Fatalf("DataDir = %s, want %s", c.DataDir, want)
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		remote, xff, want string
		trusted           []netip.Prefix
	}{
		{"203.0.113.5:1234", "1.2.3.4", "203.0.113.5", trusted},             // peer is not a trusted proxy
		{"10.0.0.2:1234", "1.2.3.4", "1.2.3.4", trusted},                    // single hop
		{"10.0.0.2:1234", "6.6.6.6, 1.2.3.4, 10.0.0.9", "1.2.3.4", trusted}, // rightmost untrusted wins
		{"10.0.0.2:1234", "", "10.0.0.2", trusted},                          // no header
		{"10.0.0.2:1234", "1.2.3.4", "10.0.0.2", nil},                       // nothing trusted
		{"10.0.0.2:1234", "garbage", "10.0.0.2", trusted},                   // unparsable header
	}
	for _, c := range cases {
		r, _ := http.NewRequest("GET", "http://hub/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r, c.trusted); got != c.want {
			t.Errorf("ClientIP(remote=%s, xff=%q) = %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestPublicURLNormalised(t *testing.T) {
	dir := t.TempDir()
	good := map[string]string{
		"HTTPS://Mon.Example.com/ovp/": "https://mon.example.com/ovp",
		"https://h/":                   "https://h",
		"http://h:8080/a/b":            "http://h:8080/a/b",
		"https://h":                    "https://h",
	}
	for in, want := range good {
		c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_PUBLIC_URL": in}))
		if err != nil || c.PublicURL != want {
			t.Errorf("%q -> %q, %v; want %q", in, c.PublicURL, err, want)
		}
	}
	for _, in := range []string{"HTTPS://X", "https://u@h", "https://h/?q", "https://h/?", "https://h/#f", "https://h#", "ftp://h", "https://"} {
		_, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_PUBLIC_URL": in}))
		if in == "HTTPS://X" {
			if err != nil {
				t.Errorf("%q must be accepted: %v", in, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("want error for public_url %q", in)
		}
	}
}

func TestTrustedProxiesUnmapped(t *testing.T) {
	dir := t.TempDir()
	c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_TRUSTED_PROXIES": "::ffff:10.0.0.0/104, ::ffff:192.168.1.1"}))
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.168.1.1/32")}
	if len(c.TrustedProxies) != 2 || c.TrustedProxies[0] != want[0] || c.TrustedProxies[1] != want[1] {
		t.Fatalf("TrustedProxies = %v", c.TrustedProxies)
	}
	r, _ := http.NewRequest("GET", "http://hub/", nil)
	r.RemoteAddr = "10.0.0.2:1"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := ClientIP(r, c.TrustedProxies); got != "1.2.3.4" {
		t.Fatalf("ClientIP = %s", got)
	}
	_, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_TRUSTED_PROXIES": "::ffff:0.0.0.0/64"}))
	if err == nil {
		t.Fatal("want error for mapped prefix shorter than /96")
	}
}

func TestTLSPairRequired(t *testing.T) {
	dir := t.TempDir()
	for _, m := range []map[string]string{{"OVP_TLS_KEY": "k.pem"}, {"OVP_TLS_CERT": "c.pem"}} {
		m["OVP_DATA_DIR"] = dir
		if _, _, err := Load(nil, env(m)); err == nil {
			t.Errorf("want error for %v", m)
		}
	}
}
