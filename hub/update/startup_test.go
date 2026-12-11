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
