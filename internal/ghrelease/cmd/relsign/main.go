// Command relsign manages the release signing key and signs SHA256SUMS.
//
//	relsign keygen [-write FILE]      generate a key pair; optionally write pubkey.go
//	relsign sign -in FILE -out FILE   sign FILE with $OVP_RELEASE_SIGNING_KEY
//	relsign verify -in FILE -sig FILE verify with the embedded public key
//	relsign check                     confirm $OVP_RELEASE_SIGNING_KEY matches the embedded public key
//	relsign pem                       print the embedded public key as PEM
//
// After keygen -write, put the output of "relsign pem" into
// deploy/install-hub.sh between "# BEGIN OVP RELEASE KEY" and
// "# END OVP RELEASE KEY" (deploy/install-hub_sig_test.go checks it).
//
// The private seed is shown exactly once, on stdout, by a successful keygen.
// No other output, file or error message ever contains it.
package main

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

const keyEnv = "OVP_RELEASE_SIGNING_KEY"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: relsign keygen|sign|verify|check|pem [flags]")
		return 2
	}
	fs := flag.NewFlagSet("relsign "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fail := func(err error) int {
		fmt.Fprintln(stderr, "relsign:", err)
		return 1
	}
	usage := func(msg string) int {
		fmt.Fprintf(stderr, "relsign %s: %s\n", args[0], msg)
		fs.Usage()
		return 2
	}
	switch args[0] {
	case "keygen":
		write := fs.String("write", "", "write the public key to this pubkey.go file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		pub, seed, err := ghrelease.GenerateKey()
		if err != nil {
			return fail(err)
		}
		// Show the key pair first: pubkey.go is only written once the
		// maintainer has the matching seed. If it cannot be shown, the pair
		// is discarded and nothing is written.
		if _, err := fmt.Fprintf(stdout, "public key: %s\nprivate key (store as the %s secret, never commit): %s\n", pub, keyEnv, seed); err != nil {
			return fail(err)
		}
		if *write != "" {
			if err := os.WriteFile(*write, []byte(ghrelease.PubkeySource(pub)), 0o644); err != nil {
				return fail(err)
			}
		}
		return 0
	case "sign":
		in := fs.String("in", "", "file to sign")
		out := fs.String("out", "", "signature file to write")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		switch {
		case fs.NArg() != 0:
			return usage("unexpected arguments")
		case *in == "" || *out == "":
			return usage("-in and -out are required")
		case sameFile(*in, *out):
			return usage("-out must not be the -in file")
		}
		key := getenv(keyEnv)
		if key == "" {
			return fail(fmt.Errorf("%s is not set", keyEnv))
		}
		data, err := os.ReadFile(*in)
		if err != nil {
			return fail(err)
		}
		sig, err := ghrelease.Sign(key, data)
		if err != nil {
			return fail(err)
		}
		if err := os.WriteFile(*out, sig, 0o644); err != nil {
			return fail(err)
		}
		return 0
	case "verify":
		in := fs.String("in", "", "signed file")
		sigPath := fs.String("sig", "", "signature file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		switch {
		case fs.NArg() != 0:
			return usage("unexpected arguments")
		case *in == "" || *sigPath == "":
			return usage("-in and -sig are required")
		}
		data, err := os.ReadFile(*in)
		if err != nil {
			return fail(err)
		}
		sig, err := os.ReadFile(*sigPath)
		if err != nil {
			return fail(err)
		}
		if err := ghrelease.VerifySums(data, sig); err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, "signature OK")
		return 0
	case "check":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if err := checkKey(getenv(keyEnv), ghrelease.PublicKeyBase64); err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, "signing key matches the embedded public key")
		return 0
	case "pem":
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if fs.NArg() != 0 {
			return usage("unexpected arguments")
		}
		out, err := publicKeyPEM(ghrelease.PublicKeyBase64)
		if err != nil {
			return fail(err)
		}
		if _, err := io.WriteString(stdout, out); err != nil {
			return fail(err)
		}
		return 0
	default:
		fmt.Fprintf(stderr, "relsign: unknown command %q\n", args[0])
		return 2
	}
}

// publicKeyPEM returns the base64 Ed25519 public key pubB64 as a
// SubjectPublicKeyInfo PEM block, the form openssl reads.
func publicKeyPEM(pubB64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return "", fmt.Errorf("the embedded public key is not a base64 Ed25519 key")
	}
	der, err := x509.MarshalPKIXPublicKey(ed25519.PublicKey(raw))
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}

// checkKey reports whether seedB64 is the private half of wantPubB64. Its
// errors never contain the seed.
func checkKey(seedB64, wantPubB64 string) error {
	if seedB64 == "" {
		return fmt.Errorf("%s is not set", keyEnv)
	}
	pub, err := ghrelease.PublicFromSeed(seedB64)
	if err != nil {
		return err
	}
	if pub != wantPubB64 {
		return fmt.Errorf("%s does not match the public key embedded in internal/ghrelease/pubkey.go", keyEnv)
	}
	return nil
}

// sameFile reports whether a and b name the same file: the same cleaned
// absolute path, or (when both exist) the same file through a link or a
// differently cased path.
func sameFile(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil && absA == absB {
		return true
	}
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}
