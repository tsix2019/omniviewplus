package installer

import (
	_ "embed"
	"strings"
)

// hubPlaceholder is replaced with the hub's own address when a script is served.
const hubPlaceholder = "@@HUB_URL@@"

//go:embed install.sh
var installSh string

//go:embed install.ps1
var installPs1 string

// render replaces the placeholder in script with hubURL. The placeholder sits
// inside single quotes, so the address must not contain anything that could
// end the quoted string or the line. Callers validate hubURL against the
// safe-charset pattern first; as a second line of defence an address holding
// a single quote, a backslash, a backtick, a line break, a NUL or any
// character outside ASCII is replaced with "", and the script then requires
// --hub (-Hub). PowerShell also ends a single-quoted string at the typographic
// quotes U+2018 to U+201B, which the ASCII rule covers.
func render(script, hubURL string) string {
	if strings.ContainsAny(hubURL, "'\\`\n\r\x00") || !isASCII(hubURL) {
		hubURL = ""
	}
	return strings.ReplaceAll(script, hubPlaceholder, hubURL)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
