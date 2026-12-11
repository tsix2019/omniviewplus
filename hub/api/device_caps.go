package api

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// toDeviceJSONWithCaps is toDeviceJSON plus the capabilities the agent
// announced in its last Hello (v0.2, devices.capabilities).
func (s *Server) toDeviceJSONWithCaps(ctx context.Context, d *store.Device) (deviceJSON, error) {
	out := s.toDeviceJSON(d)
	caps, err := s.d.Store.DeviceCapabilities(ctx, d.ID)
	if err != nil {
		return deviceJSON{}, err
	}
	out.Capabilities = caps // never nil (store.DeviceCapabilities)
	return out, nil
}
