package relay

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"time"
)

// Key errors are fixed texts: the parsers' own errors may quote key bytes.
var (
	errAPNsKey  = errors.New("relay: the APNs key must be a P-256 EC key")
	errPKCS8    = errors.New("relay: the key is not a valid PKCS #8 private key")
	errPEMBlock = errors.New("relay: expected a PEM block of type PRIVATE KEY (PKCS #8)")
	errRSAKey   = errors.New("relay: the service account key must be an RSA key")
	errNoRSAKey = errors.New("relay: no RSA key")
)

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func jwtInput(header, claims any) (string, error) {
	h, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	c, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	return b64(h) + "." + b64(c), nil
}

// signES256 returns a compact JWS signed with ES256. The signature is R||S,
// 32 bytes each (RFC 7518, section 3.4), not ASN.1. Any key but P-256 is
// refused: a larger curve would not fit the 32-byte halves.
func signES256(key *ecdsa.PrivateKey, header, claims any) (string, error) {
	if key == nil || key.Curve != elliptic.P256() {
		return "", errAPNsKey
	}
	input, err := jwtInput(header, claims)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + b64(sig), nil
}

// signRS256 returns a compact JWS signed with RSASSA-PKCS1-v1_5 and SHA-256.
func signRS256(key *rsa.PrivateKey, header, claims any) (string, error) {
	if key == nil {
		return "", errNoRSAKey
	}
	input, err := jwtInput(header, claims)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return input + "." + b64(sig), nil
}

func parsePKCS8PEM(data []byte) (any, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errPEMBlock
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errPKCS8
	}
	return k, nil
}

// ParseECPrivateKeyPEM reads an APNs authentication key (.p8): a PKCS #8
// P-256 private key.
func ParseECPrivateKeyPEM(data []byte) (*ecdsa.PrivateKey, error) {
	k, err := parsePKCS8PEM(data)
	if err != nil {
		return nil, err
	}
	ec, ok := k.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errAPNsKey
	}
	return ec, nil
}

// ParseRSAPrivateKeyPEM reads the private_key of a Google service account.
func ParseRSAPrivateKeyPEM(data []byte) (*rsa.PrivateKey, error) {
	k, err := parsePKCS8PEM(data)
	if err != nil {
		return nil, err
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errRSAKey
	}
	return rk, nil
}

// marshalJSON encodes v without HTML escaping: "<", ">" and "&" stay one
// byte each instead of six, which matters under APNs' 4096-byte cap.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// NewHTTP2Client returns a client that negotiates HTTP/2 over TLS 1.2 or
// later, as APNs requires.
func NewHTTP2Client() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ForceAttemptHTTP2 = true
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}
}
