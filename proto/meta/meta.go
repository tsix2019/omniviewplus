// Package meta holds project-wide identity constants and the build version.
// The contact e-mail address is defined here and nowhere else.
package meta

import "fmt"

const (
	Name         = "OmniViewPlus"
	Repo         = "tsix2019/omniviewplus"
	RepoURL      = "https://github.com/tsix2019/omniviewplus"
	IssuesURL    = "https://github.com/tsix2019/omniviewplus/issues"
	SiteURL      = "https://tsix2019.github.io/omniviewplus/"
	ContactEmail = "tsix2019@gmail.com"
	License      = "Apache-2.0"
)

// Injected at build time with -ldflags "-X", for example
// -X github.com/tsix2019/omniviewplus/proto/meta.Version=0.1.0
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// VersionText returns the three-line text printed by the "version"
// subcommand of the binary named binary ("ovp-hub" or "ovp-agent").
func VersionText(binary string) string {
	return fmt.Sprintf("%s %s (commit %s, built %s)\n%s · %s · %s\nContact: %s\n",
		binary, Version, Commit, Date, Name, License, RepoURL, ContactEmail)
}
