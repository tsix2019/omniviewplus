package relay

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Config is the relay configuration, read from the environment.
type Config struct {
	Listen                string         // RELAY_LISTEN, default ":8080"
	APNsKeyFile           string         // APNS_KEY_FILE
	APNsKeyID             string         // APNS_KEY_ID
	APNsTeamID            string         // APNS_TEAM_ID
	APNsTopic             string         // APNS_TOPIC, default DefaultAPNsTopic
	FCMServiceAccountFile string         // FCM_SERVICE_ACCOUNT_FILE
	TrustedProxies        []netip.Prefix // RELAY_TRUSTED_PROXIES, comma-separated IPs or CIDRs
}

// LoadConfig reads RELAY_LISTEN, APNS_KEY_FILE, APNS_KEY_ID, APNS_TEAM_ID,
// APNS_TOPIC, FCM_SERVICE_ACCOUNT_FILE and RELAY_TRUSTED_PROXIES.
func LoadConfig(getenv func(string) string) (Config, error) {
	c := Config{
		Listen:                strings.TrimSpace(getenv("RELAY_LISTEN")),
		APNsKeyFile:           strings.TrimSpace(getenv("APNS_KEY_FILE")),
		APNsKeyID:             strings.TrimSpace(getenv("APNS_KEY_ID")),
		APNsTeamID:            strings.TrimSpace(getenv("APNS_TEAM_ID")),
		APNsTopic:             strings.TrimSpace(getenv("APNS_TOPIC")),
		FCMServiceAccountFile: strings.TrimSpace(getenv("FCM_SERVICE_ACCOUNT_FILE")),
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.APNsTopic == "" {
		c.APNsTopic = DefaultAPNsTopic
	}
	for _, raw := range strings.Split(getenv("RELAY_TRUSTED_PROXIES"), ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		p, err := parseProxy(raw)
		if err != nil {
			return c, fmt.Errorf("relay: RELAY_TRUSTED_PROXIES: %q is not an IP address or CIDR", raw)
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	apns := c.APNsKeyFile != "" || c.APNsKeyID != "" || c.APNsTeamID != ""
	if apns && (c.APNsKeyFile == "" || len(c.APNsKeyID) != 10 || len(c.APNsTeamID) != 10) {
		return c, errors.New("relay: APNS_KEY_FILE, APNS_KEY_ID (10 characters) and APNS_TEAM_ID (10 characters) must be set together")
	}
	return c, nil
}

// parseProxy reads one trusted proxy: an address (a host prefix) or a CIDR.
// IPv4-mapped addresses and prefixes are unmapped, as the server unmaps the
// peer address it compares (a mapped prefix wider than the mapped range,
// under /96, is refused); zones are refused.
func parseProxy(raw string) (netip.Prefix, error) {
	if !strings.Contains(raw, "/") {
		a, err := netip.ParseAddr(raw)
		if err != nil || a.Zone() != "" {
			return netip.Prefix{}, errors.New("bad address")
		}
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	p, err := netip.ParsePrefix(raw)
	if err != nil {
		return netip.Prefix{}, err
	}
	if p.Addr().Is4In6() {
		if p.Bits() < 96 {
			return netip.Prefix{}, errors.New("mapped prefix wider than /96")
		}
		p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
	}
	return p.Masked(), nil
}

// Senders builds the configured providers. A provider without credentials
// is left out; its messages then fail with provider_error.
//
// Errors are fixed texts naming the variable: neither the file's path nor
// anything read from it, which may be key material, reaches the log.
func (c Config) Senders(clk clock.Clock) (map[string]Sender, error) {
	out := map[string]Sender{}
	if c.APNsKeyFile != "" {
		data, err := readCredential("APNS_KEY_FILE", c.APNsKeyFile)
		if err != nil {
			return nil, err
		}
		key, err := ParseECPrivateKeyPEM(data)
		if err != nil {
			return nil, credentialError("APNS_KEY_FILE", err)
		}
		out[ProviderAPNs] = NewAPNs(APNsConfig{KeyID: c.APNsKeyID, TeamID: c.APNsTeamID, Topic: c.APNsTopic, Key: key}, clk)
	}
	if c.FCMServiceAccountFile != "" {
		data, err := readCredential("FCM_SERVICE_ACCOUNT_FILE", c.FCMServiceAccountFile)
		if err != nil {
			return nil, err
		}
		sa, key, err := ParseServiceAccount(data)
		if err != nil {
			return nil, credentialError("FCM_SERVICE_ACCOUNT_FILE", err)
		}
		out[ProviderFCM] = NewFCM(FCMConfig{Account: sa, Key: key}, clk)
	}
	return out, nil
}

// readCredential reads the file named by the variable name. Its error says
// what went wrong without the path, which os errors would quote.
func readCredential(name, path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		return data, nil
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("relay: %s: the file does not exist", name)
	case errors.Is(err, fs.ErrPermission):
		return nil, fmt.Errorf("relay: %s: permission denied", name)
	default:
		return nil, fmt.Errorf("relay: %s: the file cannot be read", name)
	}
}

// credentialError prefixes the variable name to a parse error. The key
// parsers (ParseECPrivateKeyPEM, ParseServiceAccount) return fixed texts
// only, so this quotes no key material.
func credentialError(name string, err error) error {
	return fmt.Errorf("relay: %s: %s", name, strings.TrimPrefix(err.Error(), "relay: "))
}
