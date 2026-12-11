package auth

import (
	"context"
	"errors"
	"testing"
)

// A setup attempt that passed the initial lockout check before concurrent
// wrong codes locked its address must not get a verdict on its code: the
// right code is answered with *LockedError like a wrong one.
func TestInFlightSetupCodeSeesLockout(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	const want = "K7QM-2XRD-VB4N"
	keys := []string{"ip:10.0.0.50"}
	if err := e.svc.lockedErr(ctx, keys); err != nil {
		t.Fatal(err) // the attempt passes the initial check
	}
	for i := 1; i <= LoginMaxFailures; i++ { // ... and the address locks meanwhile
		e.svc.Limiter.Fail(keys[0])
	}

	for _, c := range []struct{ name, code string }{{"right code", want}, {"wrong code", "AAAA-AAAA-AAAA"}} {
		var locked *LockedError
		if err := e.svc.verifySetupCode(ctx, keys, c.code, want); !errors.As(err, &locked) || locked.JustLocked {
			t.Fatalf("in-flight setup with the %s: err = %#v; want *LockedError", c.name, err)
		}
	}
}

func TestCheckSetupCode(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	const want = "K7QM-2XRD-VB4N"
	if err := e.svc.CheckSetupCode(ctx, "k7qm2xrdvb4n", want, "10.0.0.1"); err != nil {
		t.Fatalf("right code in lower case without dashes: %v", err)
	}
	if err := e.svc.CheckSetupCode(ctx, "", "", "10.0.0.1"); !errors.Is(err, ErrInvalidSetupCode) {
		t.Fatalf("empty want: %v; want ErrInvalidSetupCode", err)
	}
	var locked *LockedError
	for i := 1; i <= LoginMaxFailures; i++ {
		err := e.svc.CheckSetupCode(ctx, "AAAA-AAAA-AAAA", want, "10.0.0.2")
		if i < LoginMaxFailures && !errors.Is(err, ErrInvalidSetupCode) {
			t.Fatalf("wrong code %d: %v; want ErrInvalidSetupCode", i, err)
		}
		if i == LoginMaxFailures && (!errors.As(err, &locked) || !locked.JustLocked) {
			t.Fatalf("wrong code %d: %#v; want a fresh *LockedError", i, err)
		}
	}
	if err := e.svc.CheckSetupCode(ctx, want, want, "10.0.0.2"); !errors.As(err, &locked) || locked.JustLocked {
		t.Fatalf("right code while locked: %#v; want *LockedError", err)
	}
	if err := e.svc.CheckSetupCode(ctx, want, want, "10.0.0.3"); err != nil {
		t.Fatalf("another address is not locked: %v", err)
	}
}
