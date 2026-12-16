//go:build linux && !ovp_no_router

package main

import (
	"encoding/json"
	"fmt"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// hiddenSample reports whether diagnose leaves a sample out of its list:
// the labels of per-client router traffic are MAC addresses of LAN devices.
func hiddenSample(metric string) bool { return metrics.IsClient(metric) }

// clientsSummary describes a clients snapshot without its MAC addresses, IP
// addresses and host names.
func clientsSummary(data []byte) string {
	var snap struct {
		Clients []json.RawMessage `json:"clients"`
		Total   int               `json:"total"`
	}
	if json.Unmarshal(data, &snap) != nil {
		return "unreadable"
	}
	return fmt.Sprintf("%d clients reported (total %d), not shown (LAN device identifiers)", len(snap.Clients), snap.Total)
}
