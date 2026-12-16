// Package deep hosts the v0.2 agent features that are not plain collectors:
// sending state snapshots and streaming container logs and (phase 5) the
// systemd journal on request.
package deep

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Sender writes one message to the live connection right away. It returns
// false when the agent is offline or the connection cannot take the message
// now (transport.Client.Send: its queue is full). It must be safe for
// concurrent use.
type Sender func(m *ovpv1.AgentMessage) bool

type Options struct {
	Collectors    []collector.Collector // the enabled collectors
	Send          Sender
	Clock         clock.Clock
	Logs          LogBackend // nil: container logs unavailable in this build
	ContainerLogs bool       // OVP_CONTAINER_LOGS
	// Journal is the systemd journal, nil where this build has none. It is
	// served only with SystemLogs (OVP_SYSTEM_LOGS) and only when New finds
	// it readable: unlike the container runtime, journalctl and the agent
	// user's groups do not change while the agent runs, so Available is
	// asked once.
	Journal    JournalBackend
	SystemLogs bool
	Logger     *slog.Logger
	// Context is the agent's shutdown context. Every log stream derives from
	// it, so ending it stops them all and refuses new ones. Default: never ends.
	Context context.Context
}

type Extension struct {
	send  Sender
	clk   clock.Clock
	log   *slog.Logger
	snaps []collector.Snapshotter
	tr    *tracker
	logs  *logManager // nil when both log sources are off
	// journalOff is the reason journal requests are refused, "" while
	// they are served.
	journalOff string
	// containers is the containers collector, nil without one. Log streams
	// are offered only while it can reach the runtime, which may start
	// after the agent: it is asked on every call, never once at start-up.
	containers collector.Snapshotter

	connected atomic.Bool
	warned    sync.Map // kind → struct{}: oversized snapshot already logged
}

// New must be called after collector.SetDeepOptions: Capabilities asks the
// collectors whether they are supported, which triggers their detection.
func New(o Options) *Extension {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Send == nil {
		o.Send = func(*ovpv1.AgentMessage) bool { return false }
	}
	if o.Context == nil {
		o.Context = context.Background()
	}
	e := &Extension{send: o.Send, clk: o.Clock, log: o.Logger, tr: newTracker()}
	for _, c := range o.Collectors {
		s, ok := c.(collector.Snapshotter)
		if !ok {
			continue
		}
		e.snaps = append(e.snaps, s)
		if s.SnapshotKind() == capability.KindContainers {
			e.containers = s
		}
	}
	var containerLogs LogBackend
	if o.ContainerLogs && o.Logs != nil && e.containers != nil {
		containerLogs = o.Logs
	}
	var systemLogs JournalBackend
	e.journalOff = systemLogsDisabled
	if o.SystemLogs {
		switch {
		case o.Journal == nil: // a lite or non-Linux build
			e.journalOff = systemLogsNotBuilt
		case o.Journal.Available():
			systemLogs, e.journalOff = o.Journal, ""
		default:
			e.journalOff = journalUnavailable(o.Journal)
		}
		if e.journalOff != "" {
			o.Logger.Warn("OVP_SYSTEM_LOGS is on, but the journal cannot be served", "reason", e.journalOff)
		}
	}
	// One manager serves both sources, so they share the stream limit.
	if containerLogs != nil || systemLogs != nil {
		e.logs = newLogManager(containerLogs, o.Send, o.Clock)
		e.logs.journal = systemLogs
		e.logs.base = o.Context
		e.logs.online = e.connected.Load
	}
	return e
}

// Capabilities is the list for Hello.capabilities. Never nil.
func (e *Extension) Capabilities() []string {
	out := []string{}
	for _, s := range e.snaps {
		if s.SnapshotSupported() {
			out = append(out, capability.ForSnapshot(s.SnapshotKind()))
		}
	}
	if e.logsAvailable() {
		out = append(out, capability.LogsContainer)
	}
	if e.logs != nil && e.logs.journal != nil {
		out = append(out, capability.LogsJournal)
	}
	return out
}

// logsAvailable reports whether container log streams can be served now:
// streaming is on and the containers collector reaches the runtime.
func (e *Extension) logsAvailable() bool {
	return e.logs != nil && e.logs.backend != nil && e.containers.SnapshotSupported()
}

// OnConnected is called once Welcome has been received.
func (e *Extension) OnConnected() {
	e.tr.reset()
	e.connected.Store(true)
}

// OnDisconnected is called when the connection is lost.
func (e *Extension) OnDisconnected() {
	e.connected.Store(false)
	if e.logs != nil {
		e.logs.cancelAll()
	}
}

// HandleHub consumes LogRequest and LogCancel. Other messages are left to
// the core loop (it returns false).
func (e *Extension) HandleHub(m *ovpv1.HubMessage) bool {
	switch b := m.GetBody().(type) {
	case *ovpv1.HubMessage_LogRequest:
		// Each source is refused with its own reason while it is off.
		req, refuse := b.LogRequest, ""
		switch {
		case req.GetSource() == validate.LogSourceJournal:
			if e.logs == nil || e.logs.journal == nil {
				refuse = e.journalOff
			}
		case e.logs == nil || e.logs.backend == nil:
			refuse = containerLogsDisabled
		case !e.logsAvailable():
			refuse = "container runtime is not available"
		}
		if refuse != "" {
			if id := req.GetStreamId(); id != 0 {
				sendEOF(e.send, id, refuse)
			}
			return true
		}
		e.logs.start(req)
		return true
	case *ovpv1.HubMessage_LogCancel:
		if e.logs != nil {
			e.logs.cancel(b.LogCancel.GetStreamId())
		}
		return true
	}
	return false
}

// Tick sends every snapshot that is due.
func (e *Extension) Tick() {
	if !e.connected.Load() {
		return
	}
	now := e.clk.Now()
	for _, s := range e.snaps {
		if !s.SnapshotSupported() {
			continue
		}
		data := s.Snapshot()
		if len(data) == 0 {
			continue
		}
		kind := s.SnapshotKind()
		if len(data) > validate.MaxSnapshotBytes {
			if _, seen := e.warned.LoadOrStore(kind, struct{}{}); !seen {
				e.log.Warn("snapshot too large, not sent", "kind", kind, "bytes", len(data))
			}
			continue
		}
		if !e.tr.due(kind, data, now) {
			continue
		}
		ok := e.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
			Snapshot: &ovpv1.Snapshot{Kind: kind, Json: data},
		}})
		if ok {
			e.tr.mark(kind, data, now)
		}
	}
}

// Run calls Tick every 5 seconds until ctx (the agent's lifetime) is done,
// then stops every log stream, refuses new ones and returns once the stream
// goroutines have finished.
func (e *Extension) Run(ctx context.Context) {
	tk := e.clk.NewTicker(snapshotTick)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			if e.logs != nil {
				e.logs.shutdown()
			}
			return
		case <-tk.C():
			e.Tick()
		}
	}
}
