package update

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

type fakeSelfUpdate struct {
	pending               bool
	confirmed, rolledBack int
	rollbackErr           error
}

func (f *fakeSelfUpdate) ops() SelfUpdate {
	return SelfUpdate{
		Pending:  func() bool { return f.pending },
		Confirm:  func() error { f.confirmed++; return nil },
		Rollback: func() error { f.rolledBack++; return f.rollbackErr },
	}
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestSettle(t *testing.T) {
	startErr := errors.New("listen tcp :4399: bind: address already in use")

	f := &fakeSelfUpdate{pending: false}
	if code := Settle(f.ops(), startErr, quiet); code != 0 || f.confirmed+f.rolledBack != 0 {
		t.Errorf("nothing pending: code %d, %+v", code, f)
	}

	f = &fakeSelfUpdate{pending: true}
	if code := Settle(f.ops(), nil, quiet); code != 0 || f.confirmed != 1 || f.rolledBack != 0 {
		t.Errorf("started fine: code %d, %+v", code, f)
	}

	f = &fakeSelfUpdate{pending: true}
	if code := Settle(f.ops(), startErr, quiet); code != selfupdate.ExitRolledBack || f.rolledBack != 1 || f.confirmed != 0 {
		t.Errorf("failed to start: code %d, %+v", code, f)
	}

	f = &fakeSelfUpdate{pending: true, rollbackErr: errors.New("rename failed")}
	if code := Settle(f.ops(), startErr, quiet); code != 1 {
		t.Errorf("rollback failed: code %d, want 1", code)
	}
}

// The data hooks run in the right order: the snapshot is restored before
// the binary is rolled back, a failed restore keeps the new binary, and a
// confirmed update discards the snapshot.
func TestSettleDataHooks(t *testing.T) {
	startErr := errors.New("listen tcp :4399: bind: address already in use")
	var calls []string
	hooks := func(f *fakeSelfUpdate, restoreErr error) SelfUpdate {
		u := f.ops()
		rollback := u.Rollback
		u.Rollback = func() error { calls = append(calls, "rollback"); return rollback() }
		u.RestoreData = func() error { calls = append(calls, "restore"); return restoreErr }
		u.DiscardData = func() { calls = append(calls, "discard") }
		return u
	}
	want := func(when string, w ...string) {
		t.Helper()
		if len(calls) != len(w) {
			t.Fatalf("%s: calls %v, want %v", when, calls, w)
		}
		for i := range w {
			if calls[i] != w[i] {
				t.Fatalf("%s: calls %v, want %v", when, calls, w)
			}
		}
		calls = nil
	}

	f := &fakeSelfUpdate{pending: false}
	Settle(hooks(f, nil), startErr, quiet)
	Settle(hooks(f, nil), nil, quiet)
	want("nothing pending")

	f = &fakeSelfUpdate{pending: true}
	if code := Settle(hooks(f, nil), nil, quiet); code != 0 || f.confirmed != 1 {
		t.Fatalf("started fine: code %d, %+v", code, f)
	}
	want("started fine", "discard")

	f = &fakeSelfUpdate{pending: true}
	if code := Settle(hooks(f, nil), startErr, quiet); code != selfupdate.ExitRolledBack || f.rolledBack != 1 {
		t.Fatalf("failed to start: code %d, %+v", code, f)
	}
	want("failed to start", "restore", "rollback")

	f = &fakeSelfUpdate{pending: true}
	if code := Settle(hooks(f, errors.New("rename failed")), startErr, quiet); code != 1 || f.rolledBack != 0 {
		t.Fatalf("restore failed: code %d, %+v; want 1 and no rollback", code, f)
	}
	want("restore failed", "restore")
}
