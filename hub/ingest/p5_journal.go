package ingest

import (
	"context"
	"errors"

	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// ErrInvalidLogRequest is returned for a unit or priority that fails
// validation. The HTTP layer checks first; this is the last line before the
// values travel to an agent.
var ErrInvalidLogRequest = errors.New("ingest: invalid log request")

// OpenJournalLog asks the device's agent for its systemd journal. unit may
// be empty (all units) or a valid unit name (validate.UnitName); priority
// may be empty (all levels) or one of emerg..debug (validate.JournalPriority).
// The stream goes through the same broker as container logs (see
// logBroker.openRequest) and is closed with CloseLog. The error is
// ErrInvalidLogRequest for a bad unit or priority, store.ErrNotFound for an
// unknown device, ErrNoCapability when the agent did not announce
// logs.journal, ErrAgentOffline, ErrTooManyStreams, or a store error.
func (h *Hub) OpenJournalLog(ctx context.Context, deviceID int64, unit, priority string, tail uint32, follow bool) (*LogStream, error) {
	if (unit != "" && !validate.UnitName(unit)) || (priority != "" && !validate.JournalPriority(priority)) {
		return nil, ErrInvalidLogRequest
	}
	caps, err := h.p2.st.DeviceCapabilities(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if !capability.Has(caps, capability.LogsJournal) {
		return nil, ErrNoCapability
	}
	return h.p2.logs.openRequest(deviceID, &ovpv1.LogRequest{
		Source: validate.LogSourceJournal, Name: unit, Priority: priority, Tail: tail, Follow: follow,
	})
}
