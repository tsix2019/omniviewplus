package upgrade

// Signed pushed upgrades (plan p2-07, D33).
//
// A release build embeds the release public key. It accepts a pushed Upgrade
// only when the message carries the release's SHA256SUMS and SHA256SUMS.sig,
// the signature verifies with that key, and the list names the agent file
// with the hash the download is then checked against. A hub cannot turn this
// off: the requirement comes from the embedded key, never from the message.
//
// The signed list does not say which release it belongs to, but the file name
// looked up in it carries the version, and resolve requires that version to
// equal Upgrade.version; apply also refuses downgrades and treats the same
// version as a no-op. So a compromised hub can at most make the agent install
// a newer version that was really released (pre-releases included).
//
// A development build has the all-zero placeholder key. It checks the
// download against the hub's sha256 only, as in phase 1, and logs that once.

import (
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// signedDigest returns the SHA-256 that the signed list in u gives for the
// agent file name. It returns nil, nil in a build without a release key, where
// the caller uses u.Sha256 instead.
func signedDigest(u *ovpv1.Upgrade, name string) ([]byte, error) {
	if !ghrelease.HasKey() {
		return nil, nil
	}
	sums, sig := u.GetSums(), u.GetSumsSig()
	if len(sums) == 0 || len(sig) == 0 {
		return nil, errors.New("the hub sent no signed checksum list; upgrade the hub, or put SHA256SUMS and SHA256SUMS.sig of this release on it; a development build of the hub never sends one")
	}
	if len(sums) > validate.MaxUpgradeSums || len(sig) > validate.MaxUpgradeSig {
		return nil, errors.New("invalid signed checksum list")
	}
	if err := ghrelease.VerifySums(sums, sig); err != nil {
		return nil, fmt.Errorf("signature check failed: %w", err)
	}
	listed, ok := ghrelease.ParseSums(sums)[name]
	if !ok {
		return nil, fmt.Errorf("the signed checksum list does not list %s", name)
	}
	digest, err := hex.DecodeString(listed) // ParseSums allows only 64 lower-case hex digits
	if err != nil {
		return nil, errors.New("invalid signed checksum list")
	}
	hubSum, err := hex.DecodeString(u.GetSha256())
	if err != nil || string(hubSum) != string(digest) {
		return nil, errors.New("the hub's sha256 differs from the signed checksum list")
	}
	return digest, nil
}
