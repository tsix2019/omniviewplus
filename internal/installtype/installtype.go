// Package installtype tells how this binary was installed. Managed installs
// (Docker images, OS packages) never replace themselves.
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

// Detect returns the install type of the running process.
func Detect() string {
	return FromEnv(os.Getenv("OVP_INSTALL_TYPE"))
}
