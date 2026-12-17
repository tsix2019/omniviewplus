package proto_test

import (
	"strings"
	"testing"
)

// DELETE /api/v1/channels/{id} also changes reports (P5-l, phase 6 items 1
// and 4); its description must say so, not only that rules lose the id.
func TestDeleteChannelDocMentionsReports(t *testing.T) {
	doc := loadSpec(t)
	item := doc.Paths.Value("/api/v1/channels/{id}")
	if item == nil || item.Delete == nil {
		t.Fatal("DELETE /api/v1/channels/{id} is missing")
	}
	ref := item.Delete.Responses.Status(204)
	if ref == nil || ref.Value == nil || ref.Value.Description == nil {
		t.Fatal("DELETE /api/v1/channels/{id} has no 204 description")
	}
	d := *ref.Value.Description
	for _, want := range []string{"escalate_channel_ids", "every report", "only with app channels", "is disabled"} {
		if !strings.Contains(d, want) {
			t.Errorf("the 204 description does not say %q:\n%s", want, d)
		}
	}
}
