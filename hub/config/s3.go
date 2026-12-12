package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
)

// S3Config holds backup.s3.* (environment: OVP_BACKUP_S3_*).
// S3 backup is off while Endpoint and Bucket are both empty.
type S3Config struct {
	Endpoint  string `yaml:"endpoint"`
	Region    string `yaml:"region"`
	Bucket    string `yaml:"bucket"`
	Prefix    string `yaml:"prefix"`
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
	Keep      int    `yaml:"keep"`
}

// DefaultS3Keep is the default number of backups kept in the bucket.
const DefaultS3Keep = 30

// ApplyEnv overlays OVP_BACKUP_S3_* on the values read from the config file
// and applies the default for Keep.
func (c *S3Config) ApplyEnv(getenv func(string) string) error {
	for _, f := range []struct {
		env string
		dst *string
	}{
		{"OVP_BACKUP_S3_ENDPOINT", &c.Endpoint},
		{"OVP_BACKUP_S3_REGION", &c.Region},
		{"OVP_BACKUP_S3_BUCKET", &c.Bucket},
		{"OVP_BACKUP_S3_PREFIX", &c.Prefix},
		{"OVP_BACKUP_S3_ACCESS_KEY", &c.AccessKey},
		{"OVP_BACKUP_S3_SECRET_KEY", &c.SecretKey},
	} {
		if v := getenv(f.env); v != "" {
			*f.dst = v
		}
	}
	if v := getenv("OVP_BACKUP_S3_KEEP"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("OVP_BACKUP_S3_KEEP: %w", err)
		}
		c.Keep = n
	}
	if c.Keep == 0 {
		c.Keep = DefaultS3Keep
	}
	if c.Keep < 1 {
		return errors.New("backup.s3.keep must be at least 1")
	}
	return nil
}

// LogValue keeps the access key and secret key out of logs. The endpoint is
// logged as scheme and host only, so user info written into it is not logged.
func (c S3Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("endpoint", RedactEndpoint(c.Endpoint)),
		slog.String("region", c.Region),
		slog.String("bucket", c.Bucket),
		slog.String("prefix", c.Prefix),
		slog.Int("keep", c.Keep),
		slog.Bool("credentials_set", c.AccessKey != "" && c.SecretKey != ""),
	)
}

// RedactEndpoint returns an S3 endpoint for printing: scheme and host only
// (the host alone when no scheme was written), so user info, a path or a
// query written into it are never printed; "(invalid)" when it does not
// parse. hub/backups3 uses it too, so there is one copy.
func RedactEndpoint(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	withScheme := strings.Contains(s, "://")
	if !withScheme {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "(invalid)"
	}
	if !withScheme {
		return u.Host
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host
}
