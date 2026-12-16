//go:build freebsd && !ovp_no_diskio

package collector

import "regexp"

// freebsdDisk matches the disk drivers listed by kern.devstat. Optical
// drives (cd*), CAM pass-through devices (pass*) and memory disks (md*)
// appear there too but are not storage worth charting.
var freebsdDisk = regexp.MustCompile(`^(ada|da|nvd|nda|vtbd|xbd|mmcsd|mfid|mfisyspd|aacd|amrd|ipsd|twed)[0-9]+$`)

func freebsdWholeDisk(name string) bool { return freebsdDisk.MatchString(name) }

func platformWholeDisk() func(string) bool { return freebsdWholeDisk }
