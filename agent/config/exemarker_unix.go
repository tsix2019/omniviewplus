//go:build !windows

package config

import "github.com/tsix2019/omniviewplus/internal/installtype"

func init() { ExeMarker = installtype.DetectTypeMarker }
