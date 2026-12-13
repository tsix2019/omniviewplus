package notify

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// ownChannel is a channel type that only lives in one dispatcher's table.
type ownChannel struct {
	typ  string
	sent chan Message
}

func (c *ownChannel) Type() string                   { return c.typ }
func (c *ownChannel) Validate(json.RawMessage) error { return nil }
func (c *ownChannel) Send(_ context.Context, _ json.RawMessage, m Message) error {
	c.sent <- m
	return nil
}

func (e *dispEnv) addTypedChannel(name, typ string) int64 {
	e.t.Helper()
	enc, err := e.d.SealConfig(json.RawMessage(`{}`))
	if err != nil {
		e.t.Fatal(err)
	}
	id, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: name, Type: typ, ConfigEnc: enc, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// Types that need state (the app channel holds the store) are added to one
// dispatcher, never to the global registry: every dispatcher and every test
// gets its own, and adding one twice in a process does not panic.
func TestDispatcherOwnChannelTable(t *testing.T) {
	e := newDispEnv(t)
	own := &ownChannel{typ: "zz-own", sent: make(chan Message, 4)}
	e.d.Use(own)

	if _, ok := Get("zz-own"); ok {
		t.Fatal("Use leaked the type into the global registry")
	}
	if c, ok := e.d.Channel("zz-own"); !ok || c != own {
		t.Fatalf("Channel(zz-own) = %v, %v", c, ok)
	}
	if c, ok := e.d.Channel("fake"); !ok || c.Type() != "fake" {
		t.Fatalf("global types must stay visible: %v, %v", c, ok)
	}
	if _, ok := e.d.Channel("nope"); ok {
		t.Fatal("unknown type found")
	}
	types := e.d.Types()
	if !sort.StringsAreSorted(types) || !slices.Contains(types, "zz-own") || !slices.Contains(types, "fake") {
		t.Fatalf("Types() = %v", types)
	}
	if slices.Contains(Types(), "zz-own") {
		t.Fatalf("global Types() lists a dispatcher's own type: %v", Types())
	}

	// The dispatcher sends to its own type.
	id := e.addTypedChannel("mine", "zz-own")
	if err := e.d.Test(context.Background(), id); err != nil {
		t.Fatalf("test send to an own type: %v", err)
	}
	if m := recv(t, own.sent); m.Event != EventTest {
		t.Fatalf("own channel got %+v", m)
	}

	// A second dispatcher has its own table: it does not know zz-own, and
	// it may add a type of the same name without panicking.
	e2 := newDispEnv(t)
	if err := e2.d.Test(context.Background(), e2.addTypedChannel("mine", "zz-own")); err == nil || !errors.Is(err, errPermanent) ||
		!strings.Contains(err.Error(), "unknown channel type") {
		t.Fatalf("another dispatcher sent to zz-own: %v", err)
	}
	e2.d.Use(&ownChannel{typ: "zz-own", sent: make(chan Message, 1)})
}

func TestDispatcherUseRefusesDuplicates(t *testing.T) {
	e := newDispEnv(t)
	e.d.Use(&ownChannel{typ: "zz-own"})
	for name, c := range map[string]Channel{
		"twice in one dispatcher": &ownChannel{typ: "zz-own"},
		"a global type":           &ownChannel{typ: "fake"},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: Use did not panic", name)
				}
			}()
			e.d.Use(c)
		}()
	}
}
