//go:build ovp_devkey

package ghrelease

// PublicKeyBase64 is the all-zero placeholder key of development builds,
// selected by the build tag ovp_devkey (used by the end-to-end tests). No
// signature verifies with it, so a build with this key is a development
// build: see SECURITY.md. Release builds never set the tag and use pubkey.go.
const PublicKeyBase64 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
