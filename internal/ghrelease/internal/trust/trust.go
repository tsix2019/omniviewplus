// Package trust holds the Ed25519 public key ghrelease verifies release
// signatures with. It exists so that only packages under internal/ghrelease
// can replace the key: ghrelease sets it once at init, and ghreleasetest
// swaps it for tests. Go's internal rule keeps every other package out, and
// ghrelease itself no longer needs the testing package (which a production
// binary would otherwise link).
package trust

import "crypto/ed25519"

// PublicKey is the key release signatures are checked against.
var PublicKey ed25519.PublicKey
