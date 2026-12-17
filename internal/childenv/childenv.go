// Package childenv builds the environment of the processes the agent starts:
// collectors' helper commands (agent/execx), service-manager commands of
// "ovp-agent install" and "uninstall", and the trial run of a downloaded
// upgrade (internal/selfupdate, which the hub shares).
package childenv

import "strings"

// Scrub returns env without the OVP_* variables, matched without regard to
// case as Windows does: they carry the agent's settings, among them the
// device and enrollment tokens (OVP_TOKEN, OVP_ENROLL_TOKEN), which no child
// process needs. The other variables keep their order.
func Scrub(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if len(kv) >= 4 && strings.EqualFold(kv[:4], "OVP_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}
