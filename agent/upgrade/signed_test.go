package upgrade

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// testReleaseKey makes ghrelease trust a fresh key pair for the test, the
// way ghtest.New does for the ovp-agent update tests, and returns its seed.
func testReleaseKey(t *testing.T) (seedB64 string) {
	t.Helper()
	pubB64, seedB64, err := ghrelease.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		t.Fatal(err)
	}
	ghreleasetest.SetPublicKey(t, ed25519.PublicKey(pub))
	return seedB64
}

// placeholderKey restores the all-zero key of development builds.
func placeholderKey(t *testing.T) {
	ghreleasetest.SetPublicKey(t, make(ed25519.PublicKey, ed25519.PublicKeySize))
}

func sign(t *testing.T, seed string, sums []byte) []byte {
	t.Helper()
	sig, err := ghrelease.Sign(seed, sums)
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestSignedDigest(t *testing.T) {
	const name = "ovp-agent_0.2.0_linux_amd64"
	payload := []byte("the released agent")
	digest := hexSum(payload)
	other := hexSum([]byte("something else"))
	seed := testReleaseKey(t)
	sums := []byte(fmt.Sprintf("%s  ovp-agent_0.2.0_linux_amd64.tar.gz\n%s  %s\n", other, digest, name))
	sig := sign(t, seed, sums)

	// msg returns an Upgrade for name with the given list and signature.
	msg := func(sums, sig []byte, sha string) *ovpv1.Upgrade {
		return &ovpv1.Upgrade{Version: "0.2.0", Sha256: sha, Sums: sums, SumsSig: sig}
	}
	big := append(bytes.Repeat([]byte("#"), validate.MaxUpgradeSums), sums...)
	dup := append(append([]byte{}, sums...), []byte(digest+"  "+name+"\n")...)
	unlisted := []byte(digest + "  ovp-agent_0.2.0_linux_arm64\n")
	crlf := append(bytes.Clone(bytes.TrimSuffix(sig, []byte("\n"))), '\r', '\n')

	cases := []struct {
		name string
		msg  *ovpv1.Upgrade
		want string // error fragment; "" means success
	}{
		{"valid", msg(sums, sig, digest), ""},
		{"valid, upper-case sha256 from the hub", msg(sums, sig, strings.ToUpper(digest)), ""},
		{"no list", msg(nil, nil, digest), "the hub sent no signed checksum list; upgrade the hub, or put SHA256SUMS and SHA256SUMS.sig of this release on it; a development build of the hub never sends one"},
		{"list without signature", msg(sums, nil, digest), "the hub sent no signed checksum list"},
		{"signature without list", msg(nil, sig, digest), "the hub sent no signed checksum list"},
		{"bad signature", msg(sums, sign(t, seed, []byte("other")), digest), "signature check failed"},
		{"tampered list", msg(append([]byte{}, sums[1:]...), sig, digest), "signature check failed"},
		{"CRLF signature", msg(sums, crlf, digest), "signature check failed"},
		{"oversized signature", msg(sums, bytes.Repeat([]byte("A"), validate.MaxUpgradeSig+1), digest), "invalid signed checksum list"},
		{"oversized list", msg(big, sign(t, seed, big), digest), "invalid signed checksum list"},
		{"name not listed", msg(unlisted, sign(t, seed, unlisted), digest), "does not list " + name},
		{"name listed twice", msg(dup, sign(t, seed, dup), digest), "does not list " + name},
		{"hub sha256 differs", msg(sums, sig, other), "the hub's sha256 differs from the signed checksum list"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := signedDigest(tc.msg, name)
			if tc.want == "" {
				if err != nil || hex.EncodeToString(got) != digest {
					t.Fatalf("got %x, %v; want %s", got, err, digest)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || got != nil {
				t.Fatalf("got %x, %v; want an error containing %q", got, err, tc.want)
			}
		})
	}
}

func TestSignedDigestWithPlaceholderKey(t *testing.T) {
	placeholderKey(t)
	for _, u := range []*ovpv1.Upgrade{
		{Version: "0.2.0", Sha256: hexSum([]byte("x"))},
		{Version: "0.2.0", Sha256: hexSum([]byte("x")), Sums: []byte("garbage"), SumsSig: []byte("garbage")},
	} {
		if got, err := signedDigest(u, "ovp-agent_0.2.0_linux_amd64"); got != nil || err != nil {
			t.Errorf("signedDigest = %x, %v; want nil, nil (sha256 only)", got, err)
		}
	}
}
