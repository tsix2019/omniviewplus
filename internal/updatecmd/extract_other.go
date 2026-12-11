//go:build !windows

package updatecmd

import "github.com/tsix2019/omniviewplus/internal/ghrelease"

// extractOwn unpacks a release archive of this OS: .tar.gz outside Windows.
// Only that format is linked into the binary; tests replace it.
var extractOwn = ghrelease.ExtractTarGz
