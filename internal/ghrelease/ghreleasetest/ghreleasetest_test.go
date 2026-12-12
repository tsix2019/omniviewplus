package ghreleasetest_test

import (
	"bytes"
	"crypto/ed25519"
	"os/exec"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/internal/trust"
)

func TestSetPublicKeySwapsAndRestores(t *testing.T) {
	orig := trust.PublicKey
	pub := make(ed25519.PublicKey, ed25519.PublicKeySize)
	pub[0] = 1
	t.Run("swap", func(t *testing.T) {
		ghreleasetest.SetPublicKey(t, pub)
		if !bytes.Equal(trust.PublicKey, pub) {
			t.Fatalf("PublicKey = %x, want %x", trust.PublicKey, pub)
		}
	})
	if !bytes.Equal(trust.PublicKey, orig) {
		t.Fatalf("PublicKey not restored after the subtest: %x", trust.PublicKey)
	}
}

// TestSetPublicKeyPanicsOutsideTests builds and runs a real (non-test)
// program that calls SetPublicKey and checks that it panics instead of
// swapping the trust anchor.
func TestSetPublicKeyPanicsOutsideTests(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program with the go tool")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go tool not found in PATH")
	}
	cmd := exec.Command(goBin, "run", "./testdata/prodcall")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("program exited successfully; output:\n%s", out)
	}
	if !strings.Contains(string(out), "SetPublicKey called outside of a test binary") {
		t.Fatalf("program did not panic with the guard message; output:\n%s", out)
	}
	if strings.Contains(string(out), "KEY SWAPPED") {
		t.Fatalf("the key was swapped in a production binary; output:\n%s", out)
	}
}
