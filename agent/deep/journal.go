package deep

import (
	"context"
	"errors"
	"io"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// JournalBackend reads the systemd journal as newline-delimited JSON.
// *journal.Reader implements it.
type JournalBackend interface {
	// Available reports whether journalctl exists and the journal is readable.
	Available() bool
	Logs(ctx context.Context, unit, priority string, tail uint32, follow bool) (io.ReadCloser, error)
}

// JournalNotBuilt says that this build has no journal reader (Options.Journal
// is nil: a lite or non-Linux agent). diagnose shows it as it is; journal
// requests are refused with it after "system logs are ".
const JournalNotBuilt = "not available in this build (needs the full Linux agent)"

const (
	containerLogsDisabled = "container logs are disabled"
	systemLogsDisabled    = "system logs are disabled"
	systemLogsNotBuilt    = "system logs are " + JournalNotBuilt
)

// journalUnavailable is the reason sent for journal requests when system
// logs are switched on but the journal cannot be read: the backend's own
// explanation when it has one (journal.Reader.Status), so that the viewer
// learns what to change.
func journalUnavailable(b JournalBackend) string {
	reason := "journalctl is missing or the journal is not readable"
	if st, ok := b.(interface{ Status() string }); ok {
		reason = st.Status()
	}
	return "system logs are unavailable: " + reason
}

// open routes an already validated request to the backend of its source.
func (m *logManager) open(ctx context.Context, req *ovpv1.LogRequest) (io.ReadCloser, error) {
	if req.Source == validate.LogSourceJournal {
		if m.journal == nil {
			return nil, errors.New(systemLogsDisabled)
		}
		return m.journal.Logs(ctx, req.Name, req.Priority, req.Tail, req.Follow)
	}
	if m.backend == nil {
		return nil, errors.New(containerLogsDisabled)
	}
	return m.backend.Logs(ctx, req.Name, req.Tail, req.Follow)
}
