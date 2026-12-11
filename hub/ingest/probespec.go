package ingest

import (
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/probe"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// AgentSupports reports whether an agent that declared caps can run p. Hub
// probes and the hub-only kinds are never sent to an agent.
func AgentSupports(p *store.Probe, caps []string) bool {
	if p.Runner == "hub" || p.DeviceID == 0 {
		return false
	}
	switch p.Kind {
	case "domain", "push":
		return false
	}
	need := probe.RequiredCapability(p.Kind, p.Params.JSONPath != "")
	return need == "" || capability.Has(caps, need)
}

// SpecsForDevice returns the probe specs to send to an agent: its enabled
// probes that it is able to run, in the order given.
func SpecsForDevice(probes []store.Probe, caps []string) []*ovpv1.ProbeSpec {
	var out []*ovpv1.ProbeSpec
	for i := range probes {
		p := &probes[i]
		if !p.Enabled || !AgentSupports(p, caps) {
			continue
		}
		out = append(out, p.Spec())
	}
	return out
}
