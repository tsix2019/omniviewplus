// Command prodcall is a non-test program used by
// TestSetPublicKeyForTestingPanicsOutsideTests: it must panic when it tries to
// replace the embedded release key.
package main

import (
	"crypto/ed25519"
	"fmt"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

// fakeTB satisfies testing.TB by embedding the interface and overriding the
// methods SetPublicKeyForTesting uses, the way a production caller could try
// to get around the TB parameter.
type fakeTB struct{ testing.TB }

func (fakeTB) Helper()          {}
func (fakeTB) Cleanup(f func()) {}

func main() {
	ghrelease.SetPublicKeyForTesting(fakeTB{}, make(ed25519.PublicKey, ed25519.PublicKeySize))
	fmt.Println("KEY SWAPPED")
}
