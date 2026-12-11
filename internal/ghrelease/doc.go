// Package ghrelease is the GitHub Releases client shared by ovp-hub and
// ovp-agent. Everything it downloads is checked against a SHA256SUMS file
// whose Ed25519 signature is verified with the embedded public key.
package ghrelease
