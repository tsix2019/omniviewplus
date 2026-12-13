package relay

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfigDefaults(t *testing.T) {
	c, err := LoadConfig(env(nil))
	if err != nil || c.Listen != ":8080" || c.APNsTopic != DefaultAPNsTopic || c.APNsKeyFile != "" || len(c.TrustedProxies) != 0 {
		t.Fatalf("defaults = %+v, %v", c, err)
	}
	s, err := c.Senders(clock.NewFake(time.Unix(0, 0)))
	if err != nil || len(s) != 0 {
		t.Fatalf("senders without credentials = %v, %v", s, err)
	}
}

func TestLoadConfigBuildsBothSenders(t *testing.T) {
	dir := t.TempDir()
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	p8 := filepath.Join(dir, "AuthKey_KEYID12345.p8")
	sa := filepath.Join(dir, "service-account.json")
	if err := os.WriteFile(p8, pemPKCS8(t, ec), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sa, serviceAccountJSON(t, rk), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(env(map[string]string{
		"RELAY_LISTEN": "127.0.0.1:9000", "APNS_KEY_FILE": p8, "APNS_KEY_ID": "KEYID12345", "APNS_TEAM_ID": "TEAMID1234",
		"APNS_TOPIC": "org.example.ovp", "FCM_SERVICE_ACCOUNT_FILE": sa, "RELAY_TRUSTED_PROXIES": "10.0.0.0/8, 127.0.0.1",
	}))
	if err != nil || c.Listen != "127.0.0.1:9000" || c.APNsTopic != "org.example.ovp" || len(c.TrustedProxies) != 2 ||
		c.TrustedProxies[1].String() != "127.0.0.1/32" {
		t.Fatalf("config = %+v, %v", c, err)
	}
	s, err := c.Senders(clock.NewFake(time.Unix(0, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s[ProviderAPNs].(*APNs); !ok {
		t.Errorf("apns sender = %T", s[ProviderAPNs])
	}
	if _, ok := s[ProviderFCM].(*FCM); !ok {
		t.Errorf("fcm sender = %T", s[ProviderFCM])
	}
}

func TestLoadConfigRejectsHalfConfiguredAPNs(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"key id only":    {"APNS_KEY_ID": "KEYID12345"},
		"no team":        {"APNS_KEY_FILE": "k.p8", "APNS_KEY_ID": "KEYID12345"},
		"short key id":   {"APNS_KEY_FILE": "k.p8", "APNS_KEY_ID": "K", "APNS_TEAM_ID": "TEAMID1234"},
		"bad proxy":      {"RELAY_TRUSTED_PROXIES": "10.0.0.0/33"},
		"bad proxy addr": {"RELAY_TRUSTED_PROXIES": "proxy.local"},
		"zoned proxy":    {"RELAY_TRUSTED_PROXIES": "fe80::1%eth0"},
		"wide v4 in v6":  {"RELAY_TRUSTED_PROXIES": "::ffff:0:0/80"},
	} {
		if _, err := LoadConfig(env(m)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Single proxy addresses become host prefixes; IPv4-mapped addresses and
// prefixes are unmapped so they match the unmapped peer address the server
// compares.
func TestLoadConfigTrustedProxyForms(t *testing.T) {
	c, err := LoadConfig(env(map[string]string{"RELAY_TRUSTED_PROXIES": " ::ffff:172.17.0.1 ,2001:db8::/48,, 192.168.1.7/24 , ::ffff:10.1.2.3/104"}))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range c.TrustedProxies {
		got = append(got, p.String())
	}
	if want := "172.17.0.1/32 2001:db8::/48 192.168.1.0/24 10.0.0.0/8"; strings.Join(got, " ") != want {
		t.Fatalf("trusted proxies = %v; want %s", got, want)
	}
}

func TestSendersReportUnreadableCredentials(t *testing.T) {
	dir := t.TempDir()
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	wrongKind := filepath.Join(dir, "rsa.p8")
	_ = os.WriteFile(wrongKind, pemPKCS8(t, rk), 0o600)
	for name, c := range map[string]Config{
		"missing p8":        {APNsKeyFile: filepath.Join(dir, "nope.p8"), APNsKeyID: "KEYID12345", APNsTeamID: "TEAMID1234"},
		"RSA key for APNs":  {APNsKeyFile: wrongKind, APNsKeyID: "KEYID12345", APNsTeamID: "TEAMID1234"},
		"missing FCM file":  {FCMServiceAccountFile: filepath.Join(dir, "nope.json")},
		"p8 as FCM account": {FCMServiceAccountFile: wrongKind},
	} {
		if _, err := c.Senders(clock.NewFake(time.Unix(0, 0))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A credential that cannot be used fails with a fixed text: it names the
// variable, never the file's path or any of its bytes.
func TestSendersErrorsAreFixedTexts(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rsaPEM := pemPKCS8(t, rk)
	secretJSON := []byte(`{"type":"service_account","private_key":"SECRET-KEY-BYTES`)
	apns := func(p string) Config {
		return Config{APNsKeyFile: p, APNsKeyID: "KEYID12345", APNsTeamID: "TEAMID1234", APNsTopic: DefaultAPNsTopic}
	}
	for _, tc := range []struct {
		name string
		c    Config
		want string
	}{
		{"missing p8", apns(filepath.Join(dir, "nope.p8")), "relay: APNS_KEY_FILE: the file does not exist"},
		{"p8 is a directory", apns(dir), "relay: APNS_KEY_FILE: the file cannot be read"},
		{"not PEM", apns(write("junk.p8", []byte("SECRET-KEY-BYTES"))), "relay: APNS_KEY_FILE: expected a PEM block of type PRIVATE KEY (PKCS #8)"},
		{"RSA key for APNs", apns(write("rsa.p8", rsaPEM)), "relay: APNS_KEY_FILE: the APNs key must be a P-256 EC key"},
		{"P-384 key for APNs", apns(write("p384.p8", pemPKCS8(t, p384))), "relay: APNS_KEY_FILE: the APNs key must be a P-256 EC key"},
		{"missing FCM file", Config{FCMServiceAccountFile: filepath.Join(dir, "nope.json")}, "relay: FCM_SERVICE_ACCOUNT_FILE: the file does not exist"},
		{"truncated FCM JSON", Config{FCMServiceAccountFile: write("sa.json", secretJSON)}, "relay: FCM_SERVICE_ACCOUNT_FILE: service account file is not valid JSON"},
		{"p8 as FCM account", Config{FCMServiceAccountFile: write("p256.p8", pemPKCS8(t, p256))}, "relay: FCM_SERVICE_ACCOUNT_FILE: service account file is not valid JSON"},
		{"EC key in FCM account", Config{FCMServiceAccountFile: write("ec-sa.json", serviceAccountJSON(t, p256))}, "relay: FCM_SERVICE_ACCOUNT_FILE: the service account key must be an RSA key"},
	} {
		_, err := tc.c.Senders(clock.NewFake(time.Unix(0, 0)))
		if err == nil || err.Error() != tc.want {
			t.Errorf("%s: err = %v; want %q", tc.name, err, tc.want)
			continue
		}
		if strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: error leaks the path or the file's contents: %v", tc.name, err)
		}
	}
}
