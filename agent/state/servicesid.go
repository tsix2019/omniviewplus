package state

import (
	"crypto/sha1"
	"encoding/binary"
	"strconv"
	"strings"
	"unicode/utf16"
)

// WindowsServiceName is the name of the agent's Windows service (spec
// section 7.7). The service runs as its virtual account NT SERVICE\<name>,
// whose SID is ServiceSID(WindowsServiceName).
const WindowsServiceName = "OmniViewPlusAgent"

// ServiceSID returns the SID Windows gives the virtual account
// NT SERVICE\<name>: S-1-5-80 followed by the SHA-1 of the upper-cased name
// in UTF-16LE, read as five little-endian 32-bit sub-authorities. It is known
// before the service exists, so the installer can grant it access first, and
// it does not depend on the display language.
func ServiceSID(name string) string {
	h := sha1.New()
	for _, u := range utf16.Encode([]rune(strings.ToUpper(name))) {
		h.Write([]byte{byte(u), byte(u >> 8)})
	}
	sum := h.Sum(nil)
	var b strings.Builder
	b.WriteString("S-1-5-80")
	for i := 0; i < len(sum); i += 4 {
		b.WriteByte('-')
		b.WriteString(strconv.FormatUint(uint64(binary.LittleEndian.Uint32(sum[i:])), 10))
	}
	return b.String()
}
