package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestS3Config_YAMLAndEnv(t *testing.T) {
	var file struct {
		Backup struct {
			S3 S3Config `yaml:"s3"`
		} `yaml:"backup"`
	}
	src := `
backup:
  s3:
    endpoint: https://s3.example.com
    region: eu-central-1
    bucket: from-file
    prefix: hub
    access_key: file-access
    secret_key: file-secret
    keep: 12
`
	if err := yaml.Unmarshal([]byte(src), &file); err != nil {
		t.Fatal(err)
	}
	c := file.Backup.S3
	want := S3Config{"https://s3.example.com", "eu-central-1", "from-file", "hub", "file-access", "file-secret", 12}
	if c != want {
		t.Fatalf("from YAML = %+v", c)
	}

	// Environment variables win over the file.
	env := map[string]string{
		"OVP_BACKUP_S3_BUCKET":     "from-env",
		"OVP_BACKUP_S3_SECRET_KEY": "env-secret",
		"OVP_BACKUP_S3_KEEP":       "5",
	}
	if err := c.ApplyEnv(func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	if c.Bucket != "from-env" || c.SecretKey != "env-secret" || c.Keep != 5 || c.Endpoint != "https://s3.example.com" || c.AccessKey != "file-access" {
		t.Fatalf("after env = %+v", c)
	}

	// Every variable is read.
	all := map[string]string{
		"OVP_BACKUP_S3_ENDPOINT": "e", "OVP_BACKUP_S3_REGION": "r", "OVP_BACKUP_S3_BUCKET": "b",
		"OVP_BACKUP_S3_PREFIX": "p", "OVP_BACKUP_S3_ACCESS_KEY": "a", "OVP_BACKUP_S3_SECRET_KEY": "s",
	}
	var e S3Config
	if err := e.ApplyEnv(func(k string) string { return all[k] }); err != nil {
		t.Fatal(err)
	}
	if e != (S3Config{"e", "r", "b", "p", "a", "s", DefaultS3Keep}) {
		t.Fatalf("env only = %+v", e)
	}
}

func TestS3Config_KeepDefaultAndErrors(t *testing.T) {
	none := func(string) string { return "" }
	var c S3Config
	if err := c.ApplyEnv(none); err != nil || c.Keep != 30 {
		t.Fatalf("default keep = %d, %v", c.Keep, err)
	}
	c = S3Config{Keep: -1}
	if err := c.ApplyEnv(none); err == nil {
		t.Fatal("negative keep accepted")
	}
	c = S3Config{}
	if err := c.ApplyEnv(func(k string) string {
		if k == "OVP_BACKUP_S3_KEEP" {
			return "many"
		}
		return ""
	}); err == nil {
		t.Fatal("non-numeric OVP_BACKUP_S3_KEEP accepted")
	}
}

func TestS3Config_LogValueHidesKeys(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	log.Info("config", "s3", S3Config{Endpoint: "https://s3.example.com", Bucket: "b", AccessKey: "AKIA-visible-id", SecretKey: "super-secret", Keep: 30})
	out := buf.String()
	if strings.Contains(out, "super-secret") || strings.Contains(out, "AKIA-visible-id") {
		t.Fatalf("keys leaked into the log: %s", out)
	}
	if !strings.Contains(out, "s3.example.com") || !strings.Contains(out, "bucket=b") {
		t.Fatalf("log lacks the non-secret fields: %s", out)
	}

	// User info written into the endpoint is not logged either.
	buf.Reset()
	log.Info("config", "s3", S3Config{Endpoint: "https://AKIAUSERINFO:SECRETUSERINFO@s3.example.com", Bucket: "b", Keep: 30})
	if out := buf.String(); strings.Contains(out, "AKIAUSERINFO") || strings.Contains(out, "SECRETUSERINFO") || !strings.Contains(out, "s3.example.com") {
		t.Fatalf("endpoint not redacted in the log: %s", out)
	}
}

func TestS3Config_ThroughLoad(t *testing.T) {
	dir := t.TempDir()
	file := "backup:\n  s3:\n    endpoint: https://s3.example.com\n    bucket: from-file\n    keep: 12\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_BACKUP_S3_BUCKET": "from-env"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s := c.Backup.S3; s.Endpoint != "https://s3.example.com" || s.Bucket != "from-env" || s.Keep != 12 {
		t.Fatalf("Backup.S3 = %+v", s)
	}

	// Without any S3 setting: off, default keep.
	c, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": t.TempDir()}))
	if err != nil || c.Backup.S3.Endpoint != "" || c.Backup.S3.Keep != DefaultS3Keep {
		t.Fatalf("defaults: %+v, %v", c.Backup.S3, err)
	}

	if _, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": t.TempDir(), "OVP_BACKUP_S3_KEEP": "-1"})); err == nil {
		t.Fatal("negative OVP_BACKUP_S3_KEEP accepted")
	}
}

// TestS3AllowHTTP: the explicit opt-in for plain http to a non-loopback S3
// endpoint (decision D27) is off by default and can be set by file, env or
// flag.
func TestS3AllowHTTP(t *testing.T) {
	dir := t.TempDir()
	c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err != nil || c.S3AllowHTTP {
		t.Fatalf("default: S3AllowHTTP = %v, %v; want false", c.S3AllowHTTP, err)
	}
	c, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_S3_ALLOW_HTTP": "true"}))
	if err != nil || !c.S3AllowHTTP {
		t.Errorf("env: S3AllowHTTP = %v, %v", c.S3AllowHTTP, err)
	}
	c, _, err = Load([]string{"--s3-allow-http=false"}, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_S3_ALLOW_HTTP": "true"}))
	if err != nil || c.S3AllowHTTP {
		t.Errorf("flag must win over env: %v, %v", c.S3AllowHTTP, err)
	}
	if _, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_S3_ALLOW_HTTP": "maybe"})); err == nil ||
		!strings.Contains(err.Error(), "OVP_S3_ALLOW_HTTP") {
		t.Errorf("invalid value: err = %v, want an error naming OVP_S3_ALLOW_HTTP", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("s3_allow_http: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir})); err != nil || !c.S3AllowHTTP {
		t.Errorf("file: S3AllowHTTP = %v, %v", c.S3AllowHTTP, err)
	}
}

// TestRedactEndpoint: only scheme and host are printed.
func TestRedactEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"https://u:p@s3.example.com": "https://s3.example.com",
		"minio.lan:9000":             "minio.lan:9000",
		"http://127.0.0.1:9000/":     "http://127.0.0.1:9000",
		"":                           "",
		"https://u:p@[":              "(invalid)",
	} {
		if got := RedactEndpoint(in); got != want {
			t.Errorf("RedactEndpoint(%q) = %q, want %q", in, got, want)
		}
	}
}
