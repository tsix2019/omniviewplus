package state

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tsix2019/omniviewplus/agent/internal/nic"
)

const fallbackIDFile = "machine-id"

// Fingerprint returns hex(SHA-256(machine-id + primary MAC)). When the OS
// offers no machine id, a random one is created once in dir and reused.
func Fingerprint(dir string) (string, error) {
	return fingerprint(dir, machineID, primaryMAC)
}

func fingerprint(dir string, osID func() string, mac func() string) (string, error) {
	id := strings.TrimSpace(osID())
	if id == "" {
		var err error
		if id, err = fallbackID(dir); err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256([]byte(id + mac()))
	return hex.EncodeToString(sum[:]), nil
}

func fallbackID(dir string) (string, error) {
	p := filepath.Join(dir, fallbackIDFile)
	if b, err := os.ReadFile(p); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, nil
		}
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	id := hex.EncodeToString(raw)
	if err := writeAtomic(dir, fallbackIDFile, []byte(id)); err != nil {
		return "", err
	}
	return id, nil
}

// primaryMAC returns the hardware address of the lowest-index interface that
// is neither loopback nor virtual, or "".
func primaryMAC() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	sort.Slice(ifs, func(i, j int) bool { return ifs[i].Index < ifs[j].Index })
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 || len(i.HardwareAddr) == 0 || nic.Virtual(i.Name) {
			continue
		}
		return i.HardwareAddr.String()
	}
	return ""
}

// parseIOPlatformUUID extracts the UUID from `ioreg -rd1 -c IOPlatformExpertDevice`.
func parseIOPlatformUUID(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, `"IOPlatformUUID"`) {
			continue
		}
		if _, v, ok := strings.Cut(line, "="); ok {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
}
