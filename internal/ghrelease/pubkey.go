//go:build !ovp_devkey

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
const PublicKeyBase64 = "qxvBURMFv7+j62VpvVhCcizA2RokQ20SOs80nGYXEmA="
