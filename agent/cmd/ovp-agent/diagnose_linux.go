//go:build linux

package main

import (
	"os"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// systemdService reports whether the host boots with systemd, whose units
// are the only services --enable-docker and --enable-smart of the install
// script change. Tests replace it.
var systemdService = func() bool {
	_, err := os.Stat("/run/systemd/system")
	return err == nil
}

// grantHint says what would give the service the rights a collector (or,
// for "journal", the system log reader) lacks. cfg is not used for
// "journal" and may be nil there.
// A package (spk, qpkg, the OpenWrt package) or a container decides those
// rights itself (the agent's image has no smartctl at all), so for them it never names the install script's options,
// not even on a systemd host such as DSM 7 (pre-flight B3). Otherwise the
// grants exist only for systemd units; elsewhere (OpenRC and procd, which
// run the agent as root) it says nothing. Other systems have no grants (see
// diagnose_other.go).
func grantHint(name string, cfg *config.Config) string {
	const containerRights = "the container's settings decide the agent's rights"
	if name != "smart" && name != "containers" && name != "journal" {
		return ""
	}
	switch typ, _ := installType(); typ {
	case installtype.Package:
		return "the package decides the agent's rights; see its install page"
	case installtype.Docker:
		// The same as the panel's smartUnavailableDocker (p3-03 B3 M3).
		if name == "smart" {
			return "the agent's Docker image has no smartctl; see " + meta.SiteURL + "guide/install-docker.html"
		}
		if name == "journal" {
			// Kept short: it follows the refusal of a log stream, whose
			// error is cut at 200 bytes.
			return containerRights
		}
		return containerRights + "; see " + meta.SiteURL + "guide/install-docker.html"
	}
	if !systemdService() {
		return ""
	}
	if name == "journal" {
		// Also right when the flag is set already: then the group was
		// created after the install, and a re-run adds it to the unit.
		return "for the service, re-run the install script with --enable-journal"
	}
	if name == "smart" {
		if cfg.EnableSmart {
			return "the service has --enable-smart already; check that the disk devices (for NVMe the namespace devices, /dev/nvme*n*) belong to the disk group"
		}
		return "for the service, re-run the install script with --enable-smart (makes the agent root-equivalent)"
	}
	if cfg.EnableDocker {
		return "the service has --enable-docker already; check that the socket belongs to the docker group, and re-run the install script if Docker was installed after the agent"
	}
	return "for the service, re-run the install script with --enable-docker (makes the agent root-equivalent)"
}
