package sso

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/tsix2019/omniviewplus/hub/api"
)

const (
	flowCookieName = "ovp_oidc"
	flowCookiePath = "/api/v1/auth/oidc"
	flowTTL        = 10 * time.Minute

	// flowKeyPurpose names the key the flow cookie is sealed with. It is
	// derived from the master key for this use only (A4-1), so no value the
	// master key seals for another purpose (the client secret, TOTP secrets,
	// channel configs) can be replayed as a flow cookie or the other way round.
	flowKeyPurpose = "ovp-oidc-flow"
)

var errFlowExpired = errors.New("sso: sign-in flow expired")

// flowState travels in an encrypted cookie between /start and /callback.
type flowState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`           // PKCE code verifier
	ExpMS    int64  `json:"e"`           // Unix milliseconds
	LinkUser int64  `json:"l,omitempty"` // non-zero: link the identity to this user instead of signing in
	Return   string `json:"r,omitempty"` // local path to open after sign-in ("" means "/")
}

// newFlowAEAD returns the AES-256-GCM cipher for flow cookies.
func newFlowAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func randToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// newFlow returns fresh random state, nonce and PKCE verifier (32 random
// bytes each) that expire flowTTL from now.
func (s *Service) newFlow(linkUser int64) (flowState, error) {
	state, err := randToken()
	if err != nil {
		return flowState{}, err
	}
	nonce, err := randToken()
	if err != nil {
		return flowState{}, err
	}
	return flowState{
		State:    state,
		Nonce:    nonce,
		Verifier: oauth2.GenerateVerifier(),
		ExpMS:    s.opt.Clock.Now().Add(flowTTL).UnixMilli(),
		LinkUser: linkUser,
	}, nil
}

// sealFlow encrypts the state (AES-256-GCM under the flow key): the browser
// can neither read it (the PKCE verifier stays secret) nor alter it.
func (s *Service) sealFlow(f flowState) (string, error) {
	if s.flowAEAD == nil {
		return "", errors.New("sso: no master key")
	}
	plain, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.flowAEAD.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := s.flowAEAD.Seal(nonce, nonce, plain, []byte(flowKeyPurpose))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// openFlow reverses sealFlow. It returns errFlowExpired for an authentic
// cookie past its expiry and another error when the value is forged or
// malformed. The errors never contain the cookie's contents.
func (s *Service) openFlow(value string) (flowState, error) {
	var f flowState
	if s.flowAEAD == nil {
		return f, errors.New("sso: no master key")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	ns := s.flowAEAD.NonceSize()
	if err != nil || len(sealed) < ns+s.flowAEAD.Overhead() {
		return f, errors.New("sso: malformed flow cookie")
	}
	plain, err := s.flowAEAD.Open(nil, sealed[:ns], sealed[ns:], []byte(flowKeyPurpose))
	if err != nil {
		return f, errors.New("sso: flow cookie failed authentication")
	}
	if err := json.Unmarshal(plain, &f); err != nil || f.State == "" || f.Nonce == "" || f.Verifier == "" {
		return flowState{}, errors.New("sso: malformed flow cookie")
	}
	if s.opt.Clock.Now().UnixMilli() >= f.ExpMS {
		return flowState{}, errFlowExpired
	}
	return f, nil
}

// flowCookie builds the cookie. Secure is decided per request by api.IsHTTPS.
func (s *Service) flowCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     flowCookieName,
		Value:    value,
		Path:     s.cookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   api.IsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	}
}

func (s *Service) setFlowCookie(w http.ResponseWriter, r *http.Request, f flowState) error {
	v, err := s.sealFlow(f)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.flowCookie(r, v, int(flowTTL/time.Second)))
	return nil
}

func (s *Service) clearFlowCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, s.flowCookie(r, "", -1))
}
