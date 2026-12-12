package transport

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Subprotocol is the WebSocket subprotocol of protocol version 1.
const Subprotocol = ovpv1.Subprotocol

// Field numbers from proto/ovp/v1/agent.proto.
const (
	fieldAgentMessageReport = 2 // AgentMessage.report
	fieldReportAgeMS        = 2 // Report.age_ms
)

// WSURL turns the hub base URL into the agent WebSocket endpoint.
func WSURL(hub string) (string, error) {
	u, err := url.Parse(hub)
	if err != nil {
		return "", fmt.Errorf("transport: bad hub URL: %w", err)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", fmt.Errorf("transport: hub URL %q must start with http:// or https://", hub)
	}
	if u.Host == "" {
		return "", fmt.Errorf("transport: hub URL %q has no host", hub)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws/agent"
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String(), nil
}

// encodeReportBody marshals a Report without age_ms. Samples beyond the
// per-frame limit are cut; of the probe results the newest are kept.
func encodeReportBody(collectedAt time.Time, samples []*ovpv1.Sample, probes []*ovpv1.ProbeResult) ([]byte, error) {
	if len(samples) > validate.MaxSamples {
		samples = samples[:validate.MaxSamples]
	}
	if over := len(probes) - validate.MaxProbeResults; over > 0 {
		probes = probes[over:]
	}
	return proto.Marshal(&ovpv1.Report{
		CollectedAtMs: collectedAt.UnixMilli(),
		Samples:       samples,
		ProbeResults:  probes,
	})
}

// frameReport builds a complete AgentMessage frame from a stored Report
// body: it appends the age_ms field to the body (protobuf fields may come in
// any order) and wraps the result as AgentMessage.report.
func frameReport(body []byte, ageMS uint32) []byte {
	inner := len(body) + protowire.SizeTag(fieldReportAgeMS) + protowire.SizeVarint(uint64(ageMS))
	out := make([]byte, 0, inner+protowire.SizeTag(fieldAgentMessageReport)+protowire.SizeVarint(uint64(inner)))
	out = protowire.AppendTag(out, fieldAgentMessageReport, protowire.BytesType)
	out = protowire.AppendVarint(out, uint64(inner))
	out = append(out, body...)
	out = protowire.AppendTag(out, fieldReportAgeMS, protowire.VarintType)
	out = protowire.AppendVarint(out, uint64(ageMS))
	return out
}
