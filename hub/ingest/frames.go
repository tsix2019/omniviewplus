package ingest

import (
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// handle processes one frame from the agent. A non-zero code asks the read
// loop to close the connection with that code and reason.
func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string) {
	return 0, ""
}
