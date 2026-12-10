package stream

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func recv(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("channel closed")
		}
		return ev
	default:
		t.Fatal("no event buffered")
		return Event{}
	}
}

func TestBusDeliversByTopic(t *testing.T) {
	b := NewBus()
	overview, cancelO := b.Subscribe([]string{"overview"})
	defer cancelO()
	both, cancelB := b.Subscribe([]string{"overview", "device:7"})
	defer cancelB()

	b.Publish("overview", "device.status", map[string]any{"id": 7, "online": true})
	b.Publish("device:7", "metrics", map[string]any{"ts": 1})
	b.Publish("alerts", "alert.fired", map[string]any{"id": 1}) // nobody listens

	ev := recv(t, overview)
	if ev.Topic != "overview" || ev.Name != "device.status" || string(ev.Data) != `{"id":7,"online":true}` {
		t.Fatalf("event = %+v (%s)", ev, ev.Data)
	}
	if len(overview) != 0 {
		t.Fatalf("overview subscriber got %d extra events", len(overview))
	}
	if ev := recv(t, both); ev.Name != "device.status" {
		t.Fatalf("first event = %+v", ev)
	}
	if ev := recv(t, both); ev.Topic != "device:7" || ev.Name != "metrics" {
		t.Fatalf("second event = %+v", ev)
	}
}

func TestBusDropsOldestWhenFull(t *testing.T) {
	b := NewBus()
	ch, cancel := b.Subscribe([]string{"overview"})
	defer cancel()
	for i := 0; i < 70; i++ {
		b.Publish("overview", "n", i)
	}
	if len(ch) != 64 {
		t.Fatalf("buffered %d events; want 64", len(ch))
	}
	if ev := recv(t, ch); string(ev.Data) != "6" {
		t.Fatalf("oldest kept event = %s; want 6 (0–5 dropped)", ev.Data)
	}
	var last Event
	for len(ch) > 0 {
		last = <-ch
	}
	if string(last.Data) != "69" {
		t.Fatalf("newest event = %s; want 69", last.Data)
	}
}

func TestBusSubscriberTracking(t *testing.T) {
	b := NewBus()
	if b.HasSubscribers("device:1") {
		t.Fatal("empty bus reports subscribers")
	}
	ch1, cancel1 := b.Subscribe([]string{"device:1", "alerts"})
	_, cancel2 := b.Subscribe([]string{"device:1", "device:1"}) // duplicates count once
	if !b.HasSubscribers("device:1") || !b.HasSubscribers("alerts") || b.HasSubscribers("overview") {
		t.Fatal("HasSubscribers is wrong")
	}
	if got := b.Topics(); !reflect.DeepEqual(got, []string{"alerts", "device:1"}) {
		t.Fatalf("Topics = %v", got)
	}
	cancel1()
	cancel1() // idempotent
	if _, ok := <-ch1; ok {
		t.Fatal("channel not closed by cancel")
	}
	if !b.HasSubscribers("device:1") || b.HasSubscribers("alerts") {
		t.Fatal("counts wrong after first cancel")
	}
	cancel2()
	if b.HasSubscribers("device:1") || len(b.Topics()) != 0 {
		t.Fatal("counts wrong after second cancel")
	}
	b.Publish("device:1", "metrics", 1) // must not panic on a closed subscriber
}

func TestBusOnSubscribeHook(t *testing.T) {
	b := NewBus()
	var mu sync.Mutex
	var got []string
	b.OnSubscribe(func(topic string) {
		mu.Lock()
		got = append(got, topic)
		mu.Unlock()
		b.HasSubscribers(topic) // the hook may call back into the bus
	})
	_, cancel := b.Subscribe([]string{"device:3"})
	defer cancel()
	if !reflect.DeepEqual(got, []string{"device:3"}) {
		t.Fatalf("hook calls = %v", got)
	}
}

func TestBusUnmarshalableDataIsDropped(t *testing.T) {
	b := NewBus()
	ch, cancel := b.Subscribe([]string{"overview"})
	defer cancel()
	b.Publish("overview", "bad", make(chan int))
	if len(ch) != 0 {
		t.Fatal("unmarshalable event was delivered")
	}
}

func TestBusConcurrentUse(t *testing.T) {
	b := NewBus()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				b.Publish("overview", "n", fmt.Sprint(i, j))
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				ch, cancel := b.Subscribe([]string{"overview"})
				select {
				case <-ch:
				default:
				}
				cancel()
			}
		}()
	}
	wg.Wait()
}
