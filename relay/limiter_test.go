package relay

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestLimiterBurstAndRefill(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk, 30)
	for i := 0; i < 30; i++ {
		if !l.Allow("tok") {
			t.Fatalf("message %d refused", i+1)
		}
	}
	if l.Allow("tok") {
		t.Fatal("31st message in the same instant was allowed")
	}
	if !l.Allow("other") {
		t.Fatal("another key shares the bucket")
	}
	clk.Advance(1999 * time.Millisecond) // 30 per minute = one every 2 s
	if l.Allow("tok") {
		t.Fatal("allowed before a token refilled")
	}
	clk.Advance(time.Millisecond)
	if !l.Allow("tok") || l.Allow("tok") {
		t.Fatal("want exactly one token after 2 s")
	}
	clk.Advance(10 * time.Minute)
	for i := 0; i < 30; i++ {
		if !l.Allow("tok") {
			t.Fatalf("after a long pause, message %d refused", i+1)
		}
	}
	if l.Allow("tok") {
		t.Fatal("the bucket grew beyond its capacity")
	}
}

func TestLimiterForgetsFullBuckets(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk, 600)
	for i := 0; i < 100; i++ {
		l.Allow(string(rune('a'+i%26)) + string(rune('a'+i/26)))
	}
	if l.Len() != 100 {
		t.Fatalf("Len = %d; want 100", l.Len())
	}
	clk.Advance(2 * time.Minute)
	l.Allow("new")
	if l.Len() != 1 {
		t.Fatalf("Len after the sweep = %d; want 1", l.Len())
	}
}

// p4-01 preflight B4/C5: the table of buckets is capped, and a full table
// refuses new keys (fails closed) instead of growing without bound.
func TestLimiterCapsBuckets(t *testing.T) {
	if MaxLimiterKeys != 10000 {
		t.Fatalf("MaxLimiterKeys = %d; want 10000 (D20)", MaxLimiterKeys)
	}
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk, 600) // refills one token every 100 ms
	l.maxKeys = 3
	for i := 0; i < 3; i++ {
		if !l.Allow(fmt.Sprint("k", i)) {
			t.Fatalf("key %d refused", i)
		}
	}
	if l.Allow("k3") {
		t.Fatal("a new key was let in while the table was full")
	}
	if !l.Allow("k0") {
		t.Fatal("a tracked key was refused because the table was full")
	}
	if l.Len() != 3 {
		t.Fatalf("Len = %d; want 3", l.Len())
	}
	// The held buckets refill within 200 ms, but a full table is swept at
	// most once a second.
	clk.Advance(500 * time.Millisecond)
	if l.Allow("k3") {
		t.Fatal("a full table was swept again within a second")
	}
	clk.Advance(500 * time.Millisecond)
	if !l.Allow("k3") {
		t.Fatal("a full table of refilled buckets was not swept")
	}
	if l.Len() != 1 {
		t.Fatalf("Len after the sweep = %d; want 1", l.Len())
	}
}

// Run with -race: Allow, the sweeps and Len share one table. The clock
// stands still during each round, so every key is allowed exactly its
// capacity, however the calls interleave; the second round starts after a
// minute, so its first calls sweep the refilled buckets concurrently.
func TestLimiterConcurrent(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk, 30)
	l.maxKeys = 50
	for round := 0; round < 2; round++ {
		var mu sync.Mutex
		allowed := map[string]int{}
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func(g int) {
				defer wg.Done()
				for i := 0; i < 200; i++ {
					key := fmt.Sprint("k", (g*200+i)%40) // 40 calls per key in all
					if l.Allow(key) {
						mu.Lock()
						allowed[key]++
						mu.Unlock()
					}
					if i%50 == 0 {
						_ = l.Len()
					}
				}
			}(g)
		}
		wg.Wait()
		if len(allowed) != 40 || l.Len() != 40 {
			t.Fatalf("round %d: %d keys allowed, Len %d; want 40, 40", round, len(allowed), l.Len())
		}
		for k, n := range allowed {
			if n != 30 {
				t.Fatalf("round %d: key %s allowed %d times; want its capacity 30", round, k, n)
			}
		}
		clk.Advance(time.Minute)
	}
}
