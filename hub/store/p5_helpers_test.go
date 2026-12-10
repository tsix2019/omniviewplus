package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// p5Store opens a fresh database in a temp dir for plan-5 store tests.
func p5Store(t *testing.T) *Store {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_800_000_000_000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
