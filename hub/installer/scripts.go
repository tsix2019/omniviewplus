package installer

import (
	_ "embed"
	"strings"
)

// hubPlaceholder is replaced with the hub's own address when a script is served.
const hubPlaceholder = "@@HUB_URL@@"

//go:embed install.sh
var installSh string

// render replaces the placeholder in script with hubURL. The placeholder sits
// inside single quotes, so the address must not contain anything that could
// end the quoted string or the line. Callers validate hubURL against the
// safe-charset pattern first; as a second line of defence an address holding
// a single quote, a backslash, a backtick, a line break or a NUL is replaced
// with "", and the script then requires --hub.
func render(script, hubURL string) string {
	if strings.ContainsAny(hubURL, "'\\`\n\r\x00") {
		hubURL = ""
	}
	return strings.ReplaceAll(script, hubPlaceholder, hubURL)
}
