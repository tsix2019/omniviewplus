// Command relsign manages the release signing key and signs SHA256SUMS.
//
//	relsign keygen [-write FILE]      generate a key pair; optionally write pubkey.go
//	relsign sign -in FILE -out FILE   sign FILE with $OVP_RELEASE_SIGNING_KEY
//	relsign verify -in FILE -sig FILE verify with the embedded public key
//	relsign check                     confirm $OVP_RELEASE_SIGNING_KEY matches the embedded public key
//
// The private seed is shown exactly once, on stdout, by a successful keygen.
// No other output, file or error message ever contains it.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
)

const keyEnv = "OVP_RELEASE_SIGNING_KEY"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: relsign keygen|sign|verify|check [flags]")
		return 2
	}
	fs := flag.NewFlagSet("relsign "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fail := func(err error) int {
		fmt.Fprintln(stderr, "relsign:", err)
		return 1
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
		if *write != "" {
			if err := os.WriteFile(*write, []byte(ghrelease.PubkeySource(pub)), 0o644); err != nil {
				return fail(err)
			}
		}
		fmt.Fprintf(stdout, "public key: %s\n", pub)
		fmt.Fprintf(stdout, "private key (store as the %s secret, never commit): %s\n", keyEnv, seed)
		return 0
	case "sign":
		in := fs.String("in", "", "file to sign")
		out := fs.String("out", "", "signature file to write")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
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
		key := getenv(keyEnv)
		if key == "" {
			return fail(fmt.Errorf("%s is not set", keyEnv))
		}
		pub, err := ghrelease.PublicFromSeed(key)
		if err != nil {
			return fail(err)
		}
		if pub != ghrelease.PublicKeyBase64 {
			return fail(fmt.Errorf("%s does not match the public key embedded in internal/ghrelease/pubkey.go", keyEnv))
		}
		fmt.Fprintln(stdout, "signing key matches the embedded public key")
		return 0
	default:
		fmt.Fprintf(stderr, "relsign: unknown command %q\n", args[0])
		return 2
	}
}
