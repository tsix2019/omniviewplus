// Package deep serves the v0.2 device endpoints: state snapshots and live
// container logs; since phase 5 also the live systemd journal.
package deep

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
)

// LogOpener is the part of *ingest.Hub the log endpoints need. Container
// and journal streams are both closed with CloseLog.
type LogOpener interface {
	OpenLog(ctx context.Context, deviceID int64, name string, tail uint32, follow bool) (*ingest.LogStream, error)
	OpenJournalLog(ctx context.Context, deviceID int64, unit, priority string, tail uint32, follow bool) (*ingest.LogStream, error)
	CloseLog(s *ingest.LogStream)
}

// Service holds the routes of this package.
type Service struct {
	st   *store.Store
	logs LogOpener
	clk  clock.Clock
	srv  *api.Server

	done     chan struct{} // closed by Shutdown
	shutOnce sync.Once
}

func New(st *store.Store, logs LogOpener, clk clock.Clock) *Service {
	return &Service{st: st, logs: logs, clk: clk, done: make(chan struct{})}
}

// RegisterRoutes adds the snapshot, container-log and journal routes to srv.
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	srv.Handle("GET /api/v1/devices/{id}/snapshots/{kind}", auth.RoleViewer, s.getSnapshot)
	srv.Handle("GET /api/v1/devices/{id}/containers/{name}/logs", auth.RoleOperator, s.containerLogs)
	srv.Handle("GET /api/v1/devices/{id}/logs/journal", auth.RoleOperator, s.journalLogs)
}

// Shutdown ends every open log stream with the eof reason "hub shutting
// down"; the HTTP server's graceful shutdown would otherwise wait for them.
// A log request that arrives afterwards gets the same eof at once, without
// asking the agent. serve calls it when shutdown begins; calling it more
// than once is harmless.
func (s *Service) Shutdown() { s.shutOnce.Do(func() { close(s.done) }) }

type snapshotEvent struct {
	Kind      string `json:"kind"`
	UpdatedAt int64  `json:"updated_at"`
}

// SnapshotPublisher returns the ingest.Options.OnSnapshot callback: it tells
// subscribers of the device topic that a snapshot changed. The per-client
// "clients" snapshot is never announced (preflight A18): the device topic is
// open to viewers, the notice alone would show that the router reports
// per-client traffic, and the operator-only clients tab polls instead.
func SnapshotPublisher(bus *stream.Bus) func(deviceID int64, kind string, updatedAtMS int64) {
	return func(deviceID int64, kind string, updatedAtMS int64) {
		if kind == capability.KindClients {
			return
		}
		bus.Publish(stream.DeviceTopic(deviceID), "snapshot", snapshotEvent{Kind: kind, UpdatedAt: updatedAtMS})
	}
}

// errDeviceNotFound is the same answer hub/api gives for an unknown device.
func errDeviceNotFound() error {
	return api.Error(http.StatusNotFound, "not_found", "not found")
}

// deviceID parses {id} and makes sure the device exists.
func (s *Service) deviceID(r *http.Request) (int64, error) {
	id, ok := api.ParseID(r.PathValue("id"))
	if !ok {
		return 0, errDeviceNotFound()
	}
	if _, err := s.st.GetDevice(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return 0, errDeviceNotFound()
		}
		return 0, err
	}
	return id, nil
}
