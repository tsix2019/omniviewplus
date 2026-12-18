package ghrelease

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/internal/trust"
)

var (
	ErrNoKey        = errors.New("ghrelease: no release public key is embedded in this build")
	ErrBadSignature = errors.New("ghrelease: SHA256SUMS signature is invalid")
	ErrNotListed    = errors.New("ghrelease: file is not listed in SHA256SUMS")
	ErrChecksum     = errors.New("ghrelease: SHA-256 mismatch")
)

// The embedded key is the trust anchor. It lives in package trust so that
// ghreleasetest can replace it in tests without this package importing
// testing.
func init() { trust.PublicKey = mustDecodeKey(PublicKeyBase64) }

func mustDecodeKey(s string) ed25519.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		panic("ghrelease: PublicKeyBase64 is not a base64 Ed25519 public key")
	}
	return ed25519.PublicKey(raw)
}

// HasKey reports whether a real release key is embedded (not the all-zero
// placeholder of development builds).
func HasKey() bool {
	return len(trust.PublicKey) == ed25519.PublicKeySize && !bytes.Equal(trust.PublicKey, make([]byte, ed25519.PublicKeySize))
}

// sigFileLen is the length of a base64-encoded Ed25519 signature.
var sigFileLen = base64.StdEncoding.EncodedLen(ed25519.SignatureSize)

// VerifySums checks sig (the contents of SHA256SUMS.sig) against sums (the
// exact bytes of SHA256SUMS) using the embedded public key.
//
// sig must be exactly what Sign produces: one standard-base64 signature,
// optionally followed by a single "\n". Anything else (other whitespace,
// embedded line breaks, CRLF, non-canonical padding) is ErrBadSignature.
// While no real key is embedded (the all-zero placeholder), or the key is
// malformed, VerifySums always returns ErrNoKey.
//
// A valid signature only proves that the release key signed this SHA256SUMS
// at some point; it does not say which release it belongs to. Callers must
// look up a versioned asset name (ovp-agent_<version>_...) whose version comes
// from the GitHub API, never from a mirror, so an older signed SHA256SUMS
// replayed by a mirror cannot list the requested file.
func VerifySums(sums, sig []byte) error {
	if !HasKey() {
		return ErrNoKey
	}
	s := strings.TrimSuffix(string(sig), "\n")
	// The length check also rejects line breaks inside the text, which the
	// base64 decoder would otherwise skip.
	if len(s) != sigFileLen {
		return ErrBadSignature
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return ErrBadSignature
	}
	if !ed25519.Verify(trust.PublicKey, sums, raw) {
		return ErrBadSignature
	}
	return nil
}

// maxNameLen bounds file names listed in SHA256SUMS.
const maxNameLen = 255

// ParseSums parses SHA256SUMS lines of the exact form
// "<64 lowercase hex>  <name>" (two spaces, as written by sha256sum and
// GoReleaser) into a map from file name to hex digest.
//
// Parsing is strict, and every rejection only makes a file "not listed", so a
// caller fails closed with ErrNotListed:
//   - lines that are not exactly in that form are skipped (uppercase hex,
//     the " *" binary marker, tabs, extra spaces and CRLF endings included);
//   - names start with a letter or digit, use only letters, digits, '.', '_',
//     '-' and '+', contain no "..", and are at most 255 bytes (see validName);
//   - a name listed more than once is dropped entirely, whatever its hashes.
//
// The same replay rule as for VerifySums applies: look up versioned asset
// names, with the version taken from the GitHub API and never from a mirror.
func ParseSums(sums []byte) map[string]string {
	out := make(map[string]string)
	dup := make(map[string]bool)
	for _, line := range strings.Split(string(sums), "\n") {
		hash, name, ok := parseSumsLine(line)
		if !ok {
			continue
		}
		if _, seen := out[name]; seen || dup[name] {
			delete(out, name)
			dup[name] = true
			continue
		}
		out[name] = hash
	}
	return out
}

func parseSumsLine(line string) (hash, name string, ok bool) {
	const hexLen = 64
	if len(line) <= hexLen+2 || line[hexLen:hexLen+2] != "  " {
		return "", "", false
	}
	hash, name = line[:hexLen], line[hexLen+2:]
	for i := 0; i < len(hash); i++ {
		if c := hash[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return "", "", false
		}
	}
	if !validName(name) {
		return "", "", false
	}
	return hash, name, true
}

// validName guarantees only that name contains no path separator ('/' or
// '\\'), no ':', no "..", no control or non-ASCII characters, and does not
// start with '.' or '-'. It does not make a name safe to create as a file:
// Windows reserved names such as "CON" or "NUL.txt" pass. Callers must not
// write files under names taken from SHA256SUMS; they look up the asset name
// they chose and write to a destination of their own.
func validName(name string) bool {
	if name == "" || len(name) > maxNameLen || strings.Contains(name, "..") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		alnum := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
		if i == 0 && !alnum {
			return false
		}
		if !alnum && c != '.' && c != '_' && c != '-' && c != '+' {
			return false
		}
	}
	return true
}

// GenerateKey returns a new key pair: the public key and the 32-byte private
// seed, both in standard base64.
func GenerateKey() (pubB64, seedB64 string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(priv.Seed()), nil
}

// decodeSeed never includes the seed or the decoder's error (which can quote
// input bytes) in its error.
func decodeSeed(seedB64 string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seedB64))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("ghrelease: signing key must be a base64-encoded 32-byte Ed25519 seed")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// Sign returns the contents of SHA256SUMS.sig for sums: the base64 signature
// followed by a newline.
func Sign(seedB64 string, sums []byte) ([]byte, error) {
	priv, err := decodeSeed(seedB64)
	if err != nil {
		return nil, err
	}
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sums)) + "\n"), nil
}

// PublicFromSeed derives the base64 public key from a base64 private seed.
func PublicFromSeed(seedB64 string) (string, error) {
	priv, err := decodeSeed(seedB64)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)), nil
}

// PubkeySource returns the full source of pubkey.go for the given public key.
func PubkeySource(pubB64 string) string {
	return `//go:build !ovp_devkey

package ghrelease

// PublicKeyBase64 is the Ed25519 public key that every release's SHA256SUMS
// is signed with. The matching private key exists only as the GitHub Actions
// secret OVP_RELEASE_SIGNING_KEY. Building with the tag ovp_devkey replaces it
// with the all-zero placeholder of development builds (pubkey_devkey.go); the
// end-to-end tests use that tag, releases never do.
//
// This file is generated. Regenerate it with:
//
//	go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go
const PublicKeyBase64 = "` + pubB64 + `"
`
}
