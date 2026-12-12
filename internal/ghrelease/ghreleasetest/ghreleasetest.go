// Package ghreleasetest lets tests replace the release public key that
// ghrelease verifies signatures with. Only test code may import it: it links
// the testing package, which production binaries are kept free of.
package ghreleasetest

import (
	"crypto/ed25519"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/internal/trust"
)

// SetPublicKey replaces the embedded public key for the duration of a test
// and restores it in tb's cleanup. Tests that use it must not run in
// parallel with other tests that verify signatures.
//
// It panics unless the running program is a test binary (testing.Testing),
// so a production build cannot swap the release trust anchor even by passing
// a fake testing.TB.
func SetPublicKey(tb testing.TB, pub ed25519.PublicKey) {
	if !testing.Testing() {
		panic("ghreleasetest: SetPublicKey called outside of a test binary")
	}
	tb.Helper()
	old := trust.PublicKey
	trust.PublicKey = pub
	tb.Cleanup(func() { trust.PublicKey = old })
}
