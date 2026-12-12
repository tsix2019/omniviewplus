//go:build !linux

package upgrade

import (
	"context"
	"errors"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// The upgrade helper is Linux only (plan p2-07, D35): New refuses
// Options.Helper here. With helperSupported false the compiler drops every
// call below, and the linker these functions and package upgradehelper, so
// Windows builds do not grow. They are plain functions, not methods: the
// linker keeps unused methods of a type that is used through an interface.
const helperSupported = false

const (
	actionConfirm  = "confirm"
	actionRollback = "rollback"
)

func applyViaHelper(context.Context, *Upgrader, string, string, int64, []byte, *ovpv1.Upgrade) (bool, error) {
	return false, errors.ErrUnsupported
}

func helperAction(context.Context, *Upgrader, string) error { return errors.ErrUnsupported }

func helperPending(*Upgrader) (bool, error) { return false, errors.ErrUnsupported }
