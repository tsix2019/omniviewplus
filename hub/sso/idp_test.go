package sso

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// testIDP is a minimal OpenID Connect provider: discovery document, JWKS and a
// token endpoint that signs ID tokens with a test RSA key. The authorization
// endpoint is played by Authorize, which stands in for the browser and the
// provider's login page.
type testIDP struct {
	t            *testing.T
	srv          *httptest.Server
	key          *rsa.PrivateKey
	clk          clock.Clock
	clientID     string
	clientSecret string

	mu             sync.Mutex
	grants         map[string]idpGrant
	tokenCalls     int
	discoveryCalls int
	Subject        string
	Claims         map[string]any
	ForceNonce     string          // when set, ID tokens carry this nonce instead of the requested one
	Discovery      map[string]any  // entries that replace those of the discovery document
	SignKey        *rsa.PrivateKey // when set, ID tokens are signed with it instead of the published key
	// Alg, when set, signs ID tokens unsafely: "none" (no signature),
	// "HS256" (HMAC with the client secret) or "HS256-pub" (HMAC with the
	// published RSA key's modulus, the key-confusion forgery).
	Alg string
}

type idpGrant struct{ nonce, challenge, redirectURI string }

func newTestIDP(t *testing.T, clk clock.Clock) *testIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &testIDP{
		t: t, key: key, clk: clk,
		clientID: "ovp", clientSecret: "s3cr3t-value",
		grants:  map[string]idpGrant{},
		Subject: "sub-alice",
		Claims:  map[string]any{"preferred_username": "alice", "email": "alice@example.com"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /jwks", p.jwks)
	mux.HandleFunc("POST /token", p.token)
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *testIDP) Issuer() string { return p.srv.URL }

// Configure changes the provider's behaviour under its lock.
func (p *testIDP) Configure(fn func(p *testIDP)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(p)
}

func (p *testIDP) TokenCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tokenCalls
}

func (p *testIDP) DiscoveryCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.discoveryCalls
}

func idpJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (p *testIDP) discovery(w http.ResponseWriter, _ *http.Request) {
	doc := map[string]any{
		"issuer":                                p.srv.URL,
		"authorization_endpoint":                p.srv.URL + "/authorize",
		"token_endpoint":                        p.srv.URL + "/token",
		"jwks_uri":                              p.srv.URL + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
	}
	p.mu.Lock()
	p.discoveryCalls++
	for k, v := range p.Discovery {
		doc[k] = v
	}
	p.mu.Unlock()
	idpJSON(w, http.StatusOK, doc)
}

func (p *testIDP) jwks(w http.ResponseWriter, _ *http.Request) {
	idpJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
		"n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.key.E)).Bytes()),
	}}})
}

// Authorize validates the authorization request the hub built and returns the
// code and state the provider would send back to the redirect URI.
func (p *testIDP) Authorize(authURL string) (code, state string) {
	p.t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		p.t.Fatalf("authorization URL: %v", err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != p.srv.URL+"/authorize" {
		p.t.Fatalf("authorization endpoint = %s", got)
	}
	q := u.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != p.clientID {
		p.t.Fatalf("authorization request = %v", q)
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		p.t.Fatalf("PKCE parameters missing: %v", q)
	}
	if q.Get("state") == "" || q.Get("nonce") == "" {
		p.t.Fatalf("state or nonce missing: %v", q)
	}
	if !slices.Contains(strings.Fields(q.Get("scope")), "openid") {
		p.t.Fatalf("scope = %q", q.Get("scope"))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	code = fmt.Sprintf("code-%d", len(p.grants)+p.tokenCalls+1)
	p.grants[code] = idpGrant{
		nonce:       q.Get("nonce"),
		challenge:   q.Get("code_challenge"),
		redirectURI: q.Get("redirect_uri"),
	}
	return code, q.Get("state")
}

func (p *testIDP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		idpJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	// x/oauth2 sends client credentials either as HTTP Basic (URL-encoded) or in the form.
	id, sec, ok := r.BasicAuth()
	if ok {
		id, _ = url.QueryUnescape(id)
		sec, _ = url.QueryUnescape(sec)
	} else {
		id, sec = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.clientID || sec != p.clientSecret {
		idpJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}

	p.mu.Lock()
	p.tokenCalls++
	code := r.PostForm.Get("code")
	g, found := p.grants[code]
	delete(p.grants, code)
	subject, forceNonce, signKey, alg := p.Subject, p.ForceNonce, p.SignKey, p.Alg
	extra := map[string]any{}
	for k, v := range p.Claims {
		extra[k] = v
	}
	p.mu.Unlock()

	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if r.PostForm.Get("grant_type") != "authorization_code" || !found ||
		r.PostForm.Get("redirect_uri") != g.redirectURI ||
		base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		idpJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}

	nonce := g.nonce
	if forceNonce != "" {
		nonce = forceNonce
	}
	now := p.clk.Now()
	claims := map[string]any{
		"iss": p.srv.URL, "sub": subject, "aud": p.clientID,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"nonce": nonce,
	}
	for k, v := range extra {
		claims[k] = v
	}
	idpJSON(w, http.StatusOK, map[string]any{
		"access_token": "test-access-token",
		"token_type":   "Bearer",
		"expires_in":   300,
		"id_token":     p.signWith(alg, claims, signKey),
	})
}

// signWith signs with alg (see testIDP.Alg); "" is RS256.
func (p *testIDP) signWith(alg string, claims map[string]any, key *rsa.PrivateKey) string {
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	switch alg {
	case "none":
		return enc(map[string]string{"alg": "none", "typ": "JWT"}) + "." + enc(claims) + "."
	case "HS256", "HS256-pub":
		secret := []byte(p.clientSecret)
		if alg == "HS256-pub" {
			secret = p.key.N.Bytes()
		}
		input := enc(map[string]string{"alg": "HS256", "kid": "k1", "typ": "JWT"}) + "." + enc(claims)
		m := hmac.New(sha256.New, secret)
		m.Write([]byte(input))
		return input + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	}
	return p.sign(claims, key)
}

// sign builds an RS256 JWT by hand (header.payload.signature, base64url without padding).
func (p *testIDP) sign(claims map[string]any, key *rsa.PrivateKey) string {
	if key == nil {
		key = p.key
	}
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	input := enc(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}
