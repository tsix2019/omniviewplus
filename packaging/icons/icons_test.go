// Package icons only holds a test: the icons themselves are written by
// make-icons.sh from site/public/logo.svg. The test checks that every file the
// NAS packages refer to exists and has the format and size its platform needs.
package icons

import (
	"image"
	_ "image/gif"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var want = map[string]image.Point{
	"packaging/icons/omniviewplus-256.png":                   {256, 256},
	"packaging/synology/spk/PACKAGE_ICON.PNG":                {64, 64},
	"packaging/synology/spk/PACKAGE_ICON_256.PNG":            {256, 256},
	"packaging/qnap/qpkg/icons/OmniViewPlusAgent.gif":        {64, 64},
	"packaging/qnap/qpkg/icons/OmniViewPlusAgent_80.gif":     {80, 80},
	"packaging/qnap/qpkg/icons/OmniViewPlusAgent_gray.gif":   {64, 64},
	"packaging/fnos/hub/ICON.PNG":                            {64, 64},
	"packaging/fnos/hub/ICON_256.PNG":                        {256, 256},
	"packaging/fnos/hub/app/ui/images/icon_64.png":           {64, 64},
	"packaging/fnos/hub/app/ui/images/icon_256.png":          {256, 256},
	"packaging/fnos/agent/ICON.PNG":                          {64, 64},
	"packaging/fnos/agent/ICON_256.PNG":                      {256, 256},
	"packaging/casaos/Apps/OmniViewPlusHub/icon.png":         {256, 256},
	"packaging/casaos/Apps/OmniViewPlusHub/screenshot-1.png": {1280, 720},
	"packaging/casaos/Apps/OmniViewPlusAgent/icon.png":       {256, 256},
}

// Fix a failure with: sh packaging/icons/make-icons.sh (needs Docker).
func TestGeneratedIcons(t *testing.T) {
	for path, size := range want {
		f, err := os.Open(filepath.Join("..", "..", filepath.FromSlash(path)))
		if err != nil {
			t.Errorf("%v (run: sh packaging/icons/make-icons.sh)", err)
			continue
		}
		cfg, format, err := image.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if wantFormat := strings.ToLower(filepath.Ext(path)[1:]); format != wantFormat {
			t.Errorf("%s is a %s image, want %s", path, format, wantFormat)
		}
		if got := (image.Point{cfg.Width, cfg.Height}); got != size {
			t.Errorf("%s is %v, want %v", path, got, size)
		}
	}
}
