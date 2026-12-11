package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func openDisplayStore(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, clk
}

func displayExec(t *testing.T, st *Store, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}
