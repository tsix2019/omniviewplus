package alert

import (
	"errors"
)

const (
	maxEscalateAfterSec = 7 * 24 * 3600
	maxEscalateChannels = 20
)

// escalation is the escalation setting of a rule (store.AlertRule's
// EscalateAfterSec and EscalateChannelIDs).
type escalation struct {
	AfterSec   int64
	ChannelIDs []int64 // never nil
}

// normalizeEscalation validates the escalation fields of a rule payload and
// returns the value to store. The channel list is de-duplicated and never nil.
func normalizeEscalation(afterSec int64, channelIDs []int64) (escalation, error) {
	if afterSec < 0 || afterSec > maxEscalateAfterSec {
		return escalation{}, errors.New("escalate_after_sec must be between 0 and 604800")
	}
	if len(channelIDs) > maxEscalateChannels {
		return escalation{}, errors.New("escalate_channel_ids must contain at most 20 ids")
	}
	ids := make([]int64, 0, len(channelIDs))
	seen := map[int64]bool{}
	for _, id := range channelIDs {
		if id <= 0 {
			return escalation{}, errors.New("escalate_channel_ids must contain positive channel ids")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return escalation{AfterSec: afterSec, ChannelIDs: ids}, nil
}
