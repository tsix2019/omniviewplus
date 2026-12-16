package validate

import (
	"bytes"
	"encoding/json"
	"regexp"

	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// LogSourceContainer is a LogRequest.Source value: container or journal
// (LogSourceJournal is in p5.go).
const LogSourceContainer = "container"

const (
	MaxSnapshotBytes = 256 << 10
	MaxLogChunkBytes = 64 << 10
	MaxLogTail       = 1000
	MaxCapabilities  = 64
)

var (
	capabilityRe    = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	containerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
)

// Capabilities drops malformed and duplicate entries, keeps order and caps
// the list at MaxCapabilities. The result is never nil.
func Capabilities(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, c := range in {
		if len(out) == MaxCapabilities {
			break
		}
		if seen[c] || !capabilityRe.MatchString(c) {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// SnapshotKind reports whether kind is a known snapshot kind.
func SnapshotKind(kind string) bool {
	for _, k := range capability.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// ContainerName reports whether s is a syntactically valid container name.
// It deliberately rejects slashes so the name is safe inside a URL path.
func ContainerName(s string) bool { return containerNameRe.MatchString(s) }

// Snapshot validates an inbound snapshot frame.
func Snapshot(s *ovpv1.Snapshot) error {
	if s == nil {
		return invalid("nil snapshot")
	}
	if !SnapshotKind(s.Kind) {
		return invalid("unknown snapshot kind")
	}
	if len(s.Json) == 0 || len(s.Json) > MaxSnapshotBytes {
		return invalid("snapshot size out of range")
	}
	// Validate the exact bytes that will be stored. Only JSON whitespace may
	// precede the opening brace (bytes.TrimSpace would also skip Unicode spaces).
	if first := bytes.TrimLeft(s.Json, " \t\n\r"); len(first) == 0 || first[0] != '{' || !json.Valid(s.Json) {
		return invalid("snapshot is not a JSON object")
	}
	return nil
}

// LogChunk validates an inbound log chunk and cleans its error text in place.
func LogChunk(c *ovpv1.LogChunk) error {
	if c == nil {
		return invalid("nil log chunk")
	}
	if c.StreamId == 0 {
		return invalid("log chunk without stream id")
	}
	if len(c.Data) > MaxLogChunkBytes {
		return invalid("log chunk too large")
	}
	c.Error = CleanString(c.Error, 256)
	return nil
}

// LogRequest validates a log request received by the agent and clamps tail.
func LogRequest(r *ovpv1.LogRequest) error {
	if r == nil {
		return invalid("nil log request")
	}
	if r.StreamId == 0 {
		return invalid("log request without stream id")
	}
	switch r.Source {
	case LogSourceContainer:
		if !ContainerName(r.Name) {
			return invalid("invalid container name")
		}
		if r.Priority != "" {
			return invalid("priority is only valid for the journal source")
		}
	case LogSourceJournal:
		if r.Name != "" && !UnitName(r.Name) {
			return invalid("invalid unit name")
		}
		if r.Priority != "" && !JournalPriority(r.Priority) {
			return invalid("invalid journal priority")
		}
	default:
		return invalid("unsupported log source")
	}
	if r.Tail > MaxLogTail {
		r.Tail = MaxLogTail
	}
	return nil
}
