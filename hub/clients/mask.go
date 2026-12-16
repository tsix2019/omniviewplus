package clients

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// canonicalMAC reports whether s is a MAC address in the form the agent
// sends (lower-case hex, colon separated, "aa:bb:cc:dd:ee:ff"). Ingest only
// checks the syntax of labels, so a series with any other label did not come
// from the clients collector and is never listed or served.
func canonicalMAC(s string) bool {
	if len(s) != len("aa:bb:cc:dd:ee:ff") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case i%3 == 2:
			if c != ':' {
				return false
			}
		case (c < '0' || c > '9') && (c < 'a' || c > 'f'):
			return false
		}
	}
	return true
}

// maskMAC hides the last three octets (the part that identifies the device;
// the first three name the vendor).
func maskMAC(mac string) string {
	if !canonicalMAC(mac) {
		return "**:**:**:**:**:**"
	}
	return mac[:8] + ":**:**:**"
}

// maskedKey is a stable, unguessable stand-in for a MAC while masking is on,
// so that the panel can still ask for one client's history.
func maskedKey(key []byte, deviceID int64, mac string) string {
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "%d|%s", deviceID, mac)
	return "m-" + hex.EncodeToString(m.Sum(nil)[:8])
}
