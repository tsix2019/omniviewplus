package alert

import (
	"bytes"
	"encoding/json"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// alertJSON is the alert object of the REST API and of the SSE events
// alert.fired and alert.resolved. Times are Unix milliseconds.
type alertJSON struct {
	ID             int64           `json:"id"`
	RuleID         *int64          `json:"rule_id"`
	DeviceID       int64           `json:"device_id"`
	DeviceName     string          `json:"device_name"`
	Key            string          `json:"key"`
	Kind           string          `json:"kind"`
	Severity       string          `json:"severity"`
	Title          string          `json:"title"`
	Detail         string          `json:"detail"`
	Value          *float64        `json:"value"`
	FiredAt        int64           `json:"fired_at"`
	ResolvedAt     *int64          `json:"resolved_at"`
	LastNotifiedAt int64           `json:"last_notified_at"`
	AckedBy        string          `json:"acked_by"`
	AckedAt        *int64          `json:"acked_at"`
	EscalatedAt    *int64          `json:"escalated_at,omitempty"` // absent until escalated
	Facts          json.RawMessage `json:"facts"`                  // an object, or null for alerts fired before p2-07
}

func toAlertJSON(a *store.Alert) alertJSON {
	return alertJSON{
		ID: a.ID, RuleID: a.RuleID, DeviceID: a.DeviceID, DeviceName: a.DeviceName, Key: a.Key, Kind: a.Kind,
		Severity: a.Severity, Title: a.Title, Detail: a.Detail, Value: a.Value, FiredAt: a.FiredAt,
		ResolvedAt: a.ResolvedAt, LastNotifiedAt: a.LastNotifiedAt, AckedBy: a.AckedBy, AckedAt: a.AckedAt,
		EscalatedAt: a.EscalatedAt, Facts: factsJSON(a.Facts),
	}
}

// factsJSON passes the stored facts through as they are when they hold a
// JSON object. It gives null for an empty value (alerts fired before the
// column existed) or anything else, so that the panel falls back to detail.
func factsJSON(s string) json.RawMessage {
	b := []byte(s)
	if !json.Valid(b) || !bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) {
		return json.RawMessage("null")
	}
	return json.RawMessage(b)
}
