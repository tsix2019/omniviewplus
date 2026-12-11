package ghrelease

import (
	"crypto/ed25519"
	"testing"
)

// SetPublicKeyForTesting replaces the embedded public key for the duration of
// a test and restores it in tb's cleanup. Tests that use it must not run in
// parallel with other tests that verify signatures.
//
// It panics unless the running program is a test binary (testing.Testing),
// so a production build cannot swap the release trust anchor even by passing
// a fake testing.TB.
func SetPublicKeyForTesting(tb testing.TB, pub ed25519.PublicKey) {
	if !testing.Testing() {
		panic("ghrelease: SetPublicKeyForTesting called outside of a test binary")
	}
	tb.Helper()
	old := publicKey
	publicKey = pub
	tb.Cleanup(func() { publicKey = old })
}
