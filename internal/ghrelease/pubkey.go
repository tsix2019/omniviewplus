package ghrelease

// PublicKeyBase64 is the Ed25519 public key that every release's SHA256SUMS
// is signed with. The matching private key exists only as the GitHub Actions
// secret OVP_RELEASE_SIGNING_KEY.
//
// This file is generated. Regenerate it with:
//
//	go run ./internal/ghrelease/cmd/relsign keygen -write internal/ghrelease/pubkey.go
const PublicKeyBase64 = "qxvBURMFv7+j62VpvVhCcizA2RokQ20SOs80nGYXEmA="
