// Package installtype tells how this binary was installed. Managed installs
// (Docker images, platform packages, package managers) never replace themselves.
package installtype

import (
	"os"
	"strings"
)

const (
	Binary  = "binary"
	Docker  = "docker"
	Package = "package"
)

// FromEnv interprets the value of OVP_INSTALL_TYPE.
func FromEnv(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case Docker:
		return Docker
	case Package:
		return Package
	}
	return Binary
}

// Detect returns the install type of the running process. OVP_INSTALL_TYPE
// wins (Docker images and platform packages set it). A command run from a
// shell lacks the service's environment, so a platform package also leaves a
// marker next to the binary (DetectTypeMarker). Package managers that cannot
// set an environment variable are recognised by where the binary lives; see
// DetectManager.
func Detect() string {
	if t := FromEnv(os.Getenv("OVP_INSTALL_TYPE")); t != Binary {
		return t
	}
	if DetectTypeMarker() == Package || DetectManager() != "" {
		return Package
	}
	return Binary
}
