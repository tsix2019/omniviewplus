package relay

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
)

func pemPKCS8(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func splitJWT(t *testing.T, tok string) (header, claims map[string]any, input string, sig []byte) {
	t.Helper()
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a compact JWS: %q", tok)
	}
	dec := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatalf("base64url: %v", err)
		}
		return b
	}
	if err := json.Unmarshal(dec(parts[0]), &header); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(dec(parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	return header, claims, parts[0] + "." + parts[1], dec(parts[2])
}

func verifyES256(t *testing.T, pub *ecdsa.PublicKey, tok string) (header, claims map[string]any) {
	t.Helper()
	header, claims, input, sig := splitJWT(t, tok)
	if len(sig) != 64 {
		t.Fatalf("ES256 signature is %d bytes; want 64 (R||S)", len(sig))
	}
	sum := sha256.Sum256([]byte(input))
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, sum[:], r, s) {
		t.Fatal("ES256 signature does not verify")
	}
	return header, claims
}

func verifyRS256(t *testing.T, pub *rsa.PublicKey, tok string) (header, claims map[string]any) {
	t.Helper()
	header, claims, input, sig := splitJWT(t, tok)
	sum := sha256.Sum256([]byte(input))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("RS256 signature does not verify: %v", err)
	}
	return header, claims
}

func TestES256RoundTrip(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	parsed, err := ParseECPrivateKeyPEM(pemPKCS8(t, key))
	if err != nil || !parsed.Equal(key) {
		t.Fatalf("ParseECPrivateKeyPEM: %v", err)
	}
	tok, err := signES256(parsed, map[string]string{"alg": "ES256", "kid": "K"}, map[string]any{"iss": "T", "iat": 5})
	if err != nil {
		t.Fatal(err)
	}
	h, c := verifyES256(t, &key.PublicKey, tok)
	if h["alg"] != "ES256" || h["kid"] != "K" || c["iss"] != "T" || c["iat"] != float64(5) {
		t.Fatalf("header %v claims %v", h, c)
	}
}

func TestRS256RoundTrip(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	parsed, err := ParseRSAPrivateKeyPEM(pemPKCS8(t, key))
	if err != nil || !parsed.Equal(key) {
		t.Fatalf("ParseRSAPrivateKeyPEM: %v", err)
	}
	tok, err := signRS256(parsed, map[string]string{"alg": "RS256", "typ": "JWT"}, map[string]any{"iss": "a@b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, c := verifyRS256(t, &key.PublicKey, tok); c["iss"] != "a@b" {
		t.Fatalf("claims %v", c)
	}
}

func TestKeyParsingRejectsTheWrongKind(t *testing.T) {
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := ParseECPrivateKeyPEM(pemPKCS8(t, rk)); err == nil {
		t.Error("an RSA key was accepted as the APNs key")
	}
	if _, err := ParseECPrivateKeyPEM(pemPKCS8(t, p384)); err == nil {
		t.Error("a P-384 key was accepted for ES256")
	}
	if _, err := ParseRSAPrivateKeyPEM(pemPKCS8(t, ec)); err == nil {
		t.Error("an EC key was accepted as the service account key")
	}
	if _, err := ParseECPrivateKeyPEM([]byte("not pem")); err == nil {
		t.Error("garbage was accepted")
	}
}

// Key errors are fixed texts: a parser error could quote key bytes.
func TestKeyParsingErrorsAreFixed(t *testing.T) {
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	badDER := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("\x30\x03SECRET-KEY-BYTES")})
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"garbage": {[]byte("SECRET not pem"), "relay: expected a PEM block of type PRIVATE KEY (PKCS #8)"},
		"bad DER": {badDER, "relay: the key is not a valid PKCS #8 private key"},
		"RSA key": {pemPKCS8(t, rk), "relay: the APNs key must be a P-256 EC key"},
		"P-384":   {pemPKCS8(t, p384), "relay: the APNs key must be a P-256 EC key"},
	} {
		if _, err := ParseECPrivateKeyPEM(c.data); err == nil || err.Error() != c.want {
			t.Errorf("%s: err = %v; want %q", name, err, c.want)
		}
	}
	if _, err := ParseRSAPrivateKeyPEM(badDER); err == nil || err.Error() != "relay: the key is not a valid PKCS #8 private key" {
		t.Errorf("RSA, bad DER: err = %v", err)
	}
}

func TestSignES256RefusesOtherCurves(t *testing.T) {
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if _, err := signES256(p384, map[string]string{"alg": "ES256"}, map[string]any{}); err == nil {
		t.Fatal("signed ES256 with a P-384 key")
	}
	if _, err := signES256(nil, map[string]string{"alg": "ES256"}, map[string]any{}); err == nil {
		t.Fatal("signed ES256 without a key")
	}
}
