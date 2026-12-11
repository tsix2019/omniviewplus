package probe

import (
	"crypto/x509"

	"github.com/tsix2019/omniviewplus/internal/clock"
	iprobe "github.com/tsix2019/omniviewplus/internal/probe"
)

// NewRunner assembles the probe runner of this agent: the allowlist, the
// root CAs of https and tls probes (nil means the system roots), ICMP if
// this process may open an ICMP socket without extra privileges, and
// container probes if the Docker API can be used. What is missing is simply
// not declared as a capability. Writes stay off (AllowWrite) until the
// caller applies the local probe_write opt-in.
func NewRunner(allow iprobe.Allowlist, clk clock.Clock, dockerHost string, roots *x509.CertPool) *iprobe.Runner {
	r := &iprobe.Runner{Allow: allow, Clock: clk, RootCAs: roots}
	if p := iprobe.NewPinger(); p != nil {
		r.Pinger = p
	}
	if ins := NewDockerInspector(dockerHost); ins != nil {
		r.Containers = ins
	}
	return r
}
