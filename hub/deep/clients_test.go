package deep_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/deep"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

// The generic snapshot route never serves the per-client "clients"
// snapshot, to any role, even when the device has one; it answers 400 before
// looking at the device, so the answer does not tell whether one exists.
func TestSnapshotEndpointDeniesClients(t *testing.T) {
	e := newEnv(t)
	doc := `{"clients":[{"mac":"a4:83:e7:12:34:56","ip":"192.168.1.23","hostname":"alice-iphone"}],"total":1}`
	if err := e.Store.SaveInventory(context.Background(), e.device, "clients", []byte(doc)); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		fmt.Sprintf("/api/v1/devices/%d/snapshots/clients", e.device),
		"/api/v1/devices/99999/snapshots/clients",
	} {
		for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin, hubtest.ReadOnly} {
			resp := e.Do(role, "GET", path, nil) // also checked against openapi.yaml
			if resp.Status != 400 || resp.ErrorCode() != "bad_request" {
				t.Errorf("%s GET %s -> %d %s, want 400 bad_request", role, path, resp.Status, resp.Body)
			}
			body := string(resp.Body)
			if strings.Contains(body, "alice-iphone") || strings.Contains(body, "a4:83:e7") {
				t.Errorf("%s GET %s leaked client data: %s", role, path, body)
			}
			if !strings.Contains(body, "/api/v1/devices/{id}/clients") {
				t.Errorf("%s GET %s: message does not point to the clients endpoint: %s", role, path, body)
			}
		}
	}
	// The four snapshot kinds still get the old message.
	resp := e.Do(auth.RoleViewer, "GET", fmt.Sprintf("/api/v1/devices/%d/snapshots/bogus", e.device), nil)
	if resp.Status != 400 || !strings.Contains(string(resp.Body), "kind must be one of containers, smart, pools, services") {
		t.Errorf("GET snapshots/bogus -> %d %s", resp.Status, resp.Body)
	}
}

// Preflight A18: the SSE "snapshot" notice is never published for clients.
func TestSnapshotPublisherSkipsClients(t *testing.T) {
	bus := stream.NewBus()
	events, cancel := bus.Subscribe([]string{"device:7"})
	defer cancel()
	pub := deep.SnapshotPublisher(bus)
	pub(7, "clients", 1790000000100)
	pub(7, "smart", 1790000000123)
	select {
	case ev := <-events:
		if string(ev.Data) != `{"kind":"smart","updated_at":1790000000123}` {
			t.Fatalf("first event = %+v data=%s; the clients notice was published", ev, ev.Data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event published")
	}
}
