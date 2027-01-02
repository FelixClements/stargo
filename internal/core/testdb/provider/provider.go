// Package provider is a small sign-in service (OpenID Connect) for tests.
package provider

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// Provider returns the claims that a test puts in it.
type Provider struct {
	*httptest.Server
	IDToken, UserInfo map[string]any
	UserInfoStatus    int
	Verifier          string
	Refusal           string // what it answers to a code, when it does not accept it
}

func New(t *testing.T) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{UserInfoStatus: http.StatusOK}
	mux := http.NewServeMux()
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	answer := func(path string, value func(*http.Request) any) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(value(r)); err != nil {
				t.Error(err)
			}
		})
	}
	answer("/.well-known/openid-configuration", func(*http.Request) any {
		return map[string]any{
			"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/keys", "userinfo_endpoint": p.URL + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		}
	})
	answer("/keys", func(*http.Request) any {
		return jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), Algorithm: "RS256", Use: "sig"}}}
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer a" {
			t.Errorf("user info was asked with authorization %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(p.UserInfoStatus)
		if err := json.NewEncoder(w).Encode(p.UserInfo); err != nil {
			t.Error(err)
		}
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if p.Refusal != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"error": %q}`, p.Refusal)
			return
		}
		p.Verifier = r.FormValue("code_verifier")
		payload, err := json.Marshal(p.IDToken)
		if err != nil {
			t.Error(err)
		}
		signed, err := signer.Sign(payload)
		if err != nil {
			t.Error(err)
		}
		compact, err := signed.CompactSerialize()
		if err != nil {
			t.Error(err)
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"access_token": "a", "token_type": "Bearer", "id_token": compact}); err != nil {
			t.Error(err)
		}
	})
	p.IDToken = map[string]any{
		"iss": p.URL, "aud": "app", "sub": "s1", "exp": time.Now().Add(time.Hour).Unix(),
		"email": "a@example.com", "name": "A", "groups": []string{"staff"}, "nonce": "n",
	}
	p.UserInfo = map[string]any{"sub": "s1"}
	return p
}
