package saasauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

func signJWT(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	body, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	part := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(part))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return part + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func TestGoogleVerifierWithSignedOIDCTokens(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	invalidKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://accounts.google.com"
	const client = "client-test"
	const nonce = "nonce-test"
	const pkce = "pkce-test"
	var raw string
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ParseForm() != nil || r.Form.Get("code_verifier") != pkce {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "fake-access", "token_type": "Bearer", "id_token": raw})
	}))
	defer endpoint.Close()
	g := &Google{config: oauth2.Config{ClientID: client, ClientSecret: "fake-secret", RedirectURL: "https://saas.example.test" + CallbackPath,
		Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: endpoint.URL, AuthStyle: oauth2.AuthStyleInParams},
		Scopes:   []string{"openid", "email", "profile"}},
		verifier: oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{ClientID: client})}
	authURL, err := url.Parse(g.AuthorizationURL("state-test", nonce, strings.Repeat("a", 43)))
	if err != nil || authURL.Query().Get("code_challenge_method") != "S256" || authURL.Query().Get("nonce") != nonce ||
		authURL.Query().Get("state") != "state-test" {
		t.Fatal("missing PKCE/nonce/state")
	}
	for _, tc := range []struct {
		name             string
		change           map[string]any
		invalidSignature bool
		ok               bool
	}{
		{"valid", nil, false, true},
		{"wrong audience", map[string]any{"aud": "other-client"}, false, false},
		{"wrong issuer", map[string]any{"iss": "https://attacker.invalid"}, false, false},
		{"wrong nonce", map[string]any{"nonce": "other"}, false, false},
		{"unverified email", map[string]any{"email_verified": false}, false, false},
		{"expired", map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}, false, false},
		{"wrong azp", map[string]any{"azp": "other-client"}, false, false},
		{"forged signature", nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := map[string]any{"iss": issuer, "aud": client, "sub": "stable-sub", "iat": time.Now().Unix(),
				"exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "email": "a@example.test", "email_verified": true, "name": "A"}
			for k, v := range tc.change {
				claims[k] = v
			}
			signer := key
			if tc.invalidSignature {
				signer = invalidKey
			}
			raw = signJWT(t, signer, claims)
			identity, err := g.Verify(context.Background(), "code-test", pkce, nonce)
			if (err == nil) != tc.ok || (tc.ok && identity.Subject != "stable-sub") {
				t.Fatalf("verification result unexpected: %v %v", identity, err)
			}
		})
	}
}
