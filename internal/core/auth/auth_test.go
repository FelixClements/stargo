package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/core/users"
)

// provider is a small OIDC provider. Tests change the claims it returns.
type provider struct {
	*httptest.Server
	idToken, userInfo map[string]any
	userInfoStatus    int
	verifier          string
}

func newProvider(t *testing.T) *provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &provider{userInfoStatus: http.StatusOK}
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
		w.WriteHeader(p.userInfoStatus)
		if err := json.NewEncoder(w).Encode(p.userInfo); err != nil {
			t.Error(err)
		}
	})
	answer("/token", func(r *http.Request) any {
		p.verifier = r.FormValue("code_verifier")
		payload, err := json.Marshal(p.idToken)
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
		return map[string]any{"access_token": "a", "token_type": "Bearer", "id_token": compact}
	})
	p.idToken = map[string]any{
		"iss": p.URL, "aud": "app", "sub": "s1", "exp": time.Now().Add(time.Hour).Unix(),
		"email": "a@example.com", "name": "A", "groups": []string{"staff"}, "nonce": "n",
	}
	p.userInfo = map[string]any{"sub": "s1"}
	return p
}

func (p *provider) auth(database *db.Database) *Auth {
	return New(config.Config{PublicURL: "https://app.example.com"}, Config{
		Issuer: p.URL, ClientID: "app", ClientSecret: "secret", Scopes: []string{"openid"},
		AdminClaim: "groups", AdminValue: "admins", SSO: true, SSOSession: time.Hour,
	}, teams.Welcome{}, database, nil)
}

func TestIDTokenChecks(t *testing.T) {
	for name, test := range map[string]struct {
		change    func(p *provider)
		wantError bool
		wantAdmin bool
	}{
		"normal user":              {func(*provider) {}, false, false},
		"admin in a list":          {func(p *provider) { p.idToken["groups"] = []string{"staff", "admins"} }, false, true},
		"admin as one text":        {func(p *provider) { p.idToken["groups"] = "admins" }, false, true},
		"only part of the text":    {func(p *provider) { p.idToken["groups"] = "admins-emea" }, false, false},
		"admin only in user info":  {func(p *provider) { delete(p.idToken, "groups"); p.userInfo["groups"] = []string{"admins"} }, false, true},
		"user info of someone":     {func(p *provider) { delete(p.idToken, "groups"); p.userInfo["sub"] = "s2" }, true, false},
		"token for another app":    {func(p *provider) { p.idToken["aud"] = "other" }, true, false},
		"token of another issuer":  {func(p *provider) { p.idToken["iss"] = "https://evil.example" }, true, false},
		"expired token":            {func(p *provider) { p.idToken["exp"] = time.Now().Add(-time.Hour).Unix() }, true, false},
		"token of another sign-in": {func(p *provider) { p.idToken["nonce"] = "other" }, true, false},
		"token without nonce":      {func(p *provider) { delete(p.idToken, "nonce") }, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			test.change(p)
			identity, err := p.auth(nil).sso.finish(t.Context(), attempt{State: "s", Nonce: "n", Verifier: "v", Next: "/"}, "code")
			if (err != nil) != test.wantError {
				t.Fatalf("got error %v, want error: %v", err, test.wantError)
			}
			if identity.IsAdmin != test.wantAdmin {
				t.Errorf("got admin %v, want %v", identity.IsAdmin, test.wantAdmin)
			}
			if identity.EmailVerified != nil {
				t.Errorf("got %v about the address, want nothing", *identity.EmailVerified)
			}
			if p.verifier != "v" {
				t.Errorf("the PKCE verifier was not sent")
			}
		})
	}
}

func TestWhetherTheAddressWasChecked(t *testing.T) {
	yes, no := new(true), new(false)
	for name, test := range map[string]struct {
		idToken, userInfo map[string]any
		want              *bool
	}{
		"not said":                         {nil, nil, nil},
		"yes":                              {map[string]any{"email_verified": true}, nil, yes},
		"yes as text":                      {map[string]any{"email_verified": "true"}, nil, yes},
		"no":                               {map[string]any{"email_verified": false}, nil, no},
		"no as text":                       {map[string]any{"email_verified": "False"}, nil, no},
		"a number":                         {map[string]any{"email_verified": 1}, nil, no},
		"empty":                            {map[string]any{"email_verified": nil}, nil, no},
		"only user info says yes":          {nil, map[string]any{"email": "a@example.com", "email_verified": true}, yes},
		"yes, but not about which address": {nil, map[string]any{"email_verified": true}, no},
		"null, and user info says yes":     {map[string]any{"email_verified": nil}, map[string]any{"email": "a@example.com", "email_verified": true}, yes},
		"null in user info":                {nil, map[string]any{"email": "a@example.com", "email_verified": nil}, no},
		"a number in user info":            {nil, map[string]any{"email": "a@example.com", "email_verified": 1}, no},
		"empty text in user info":          {nil, map[string]any{"email": "a@example.com", "email_verified": ""}, no},
		"no as text in user info":          {nil, map[string]any{"email": "a@example.com", "email_verified": "False"}, no},
		"other capitals in the ID token":   {map[string]any{"email": "Alice@example.com"}, map[string]any{"email": "alice@example.com", "email_verified": true}, yes},
		"a letter that looks the same":     {map[string]any{"email": "\u212aim@example.com"}, map[string]any{"email": "kim@example.com", "email_verified": true}, no},
		"twice an address that is refused": {map[string]any{"email": "\u212aim@example.com"}, map[string]any{"email": "\u212aim@example.com", "email_verified": true}, no},
		"address only in user info":        {map[string]any{"email": nil}, map[string]any{"email": "a@example.com", "email_verified": true}, yes},
		// The app needs this answer for the address, so it must be able to read it.
		"null, with the address":           {map[string]any{"email": nil}, map[string]any{"email": "a@example.com", "email_verified": nil}, no},
		"a number, with the address":       {map[string]any{"email": nil}, map[string]any{"email": "a@example.com", "email_verified": 1}, no},
		"empty text, with the address":     {map[string]any{"email": nil}, map[string]any{"email": "a@example.com", "email_verified": ""}, no},
		"no as text, with the address":     {map[string]any{"email": nil}, map[string]any{"email": "a@example.com", "email_verified": "False"}, no},
		"yes in the ID token, about none":  {map[string]any{"email": nil, "email_verified": true}, map[string]any{"email": "a@example.com"}, no},
		"each says something else":         {map[string]any{"email": nil, "email_verified": true}, map[string]any{"email": "a@example.com", "email_verified": false}, no},
		"the one with the address wins":    {map[string]any{"email": nil, "email_verified": false}, map[string]any{"email": "a@example.com", "email_verified": true}, yes},
		"user info of another user":        {nil, map[string]any{"sub": "s2", "email": "a@example.com", "email_verified": true}, no},
		"only user info says no":           {nil, map[string]any{"email_verified": false}, no},
		"user info is about another one":   {nil, map[string]any{"email": "b@example.com", "email_verified": true}, no},
		"the ID token wins from user info": {map[string]any{"email_verified": false}, map[string]any{"email_verified": true}, no},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			maps.Copy(p.idToken, test.idToken)
			maps.Copy(p.userInfo, test.userInfo)
			identity, err := p.auth(nil).sso.finish(t.Context(), attempt{State: "s", Nonce: "n", Verifier: "v", Next: "/"}, "code")
			if err != nil || identity.Email == "" {
				t.Fatalf("got address %q and error %v", identity.Email, err)
			}
			if got := identity.EmailVerified; (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

// A provider whose user info does not work must not lock out everybody. It does stop signing in when
// the app needs that answer to know who this is, or which rights they have.
func TestUserInfoThatFails(t *testing.T) {
	for missing, wantError := range map[string]bool{"email_verified": false, "email": true, "groups": true} {
		p := newProvider(t)
		p.userInfoStatus = http.StatusInternalServerError
		p.idToken["email_verified"] = true
		delete(p.idToken, missing)
		identity, err := p.auth(nil).sso.finish(t.Context(), attempt{State: "s", Nonce: "n", Verifier: "v", Next: "/"}, "code")
		if (err != nil) != wantError {
			t.Errorf("without %s: got error %v, want error: %v", missing, err, wantError)
		}
		if !wantError && (identity.EmailVerified == nil || *identity.EmailVerified) {
			t.Errorf("without %s: got %+v, want an address that is not checked", missing, identity)
		}
	}
}

// visit sends a request with cookies and returns the answer.
func visit(a *Auth, method, target string, cookies []*http.Cookie) *http.Response {
	r := httptest.NewRequest(method, target, nil)
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	a.Routes().ServeHTTP(w, r)
	return w.Result()
}

func TestCallbackNeedsTheBrowserThatStarted(t *testing.T) {
	a := newProvider(t).auth(testdb.New(t))
	started := visit(a, "GET", "/auth/login", nil)
	location, err := url.Parse(started.Header.Get("Location"))
	if err != nil || location.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("got redirect to %v, want the provider with PKCE", location)
	}
	callback := "/auth/callback?code=c&state=" + location.Query().Get("state")
	if got := visit(a, "GET", callback, nil).StatusCode; got != http.StatusBadRequest {
		t.Errorf("without cookie: got status %d, want 400", got)
	}
	if got := visit(a, "GET", "/auth/callback?code=c&state=other", started.Cookies()).StatusCode; got != http.StatusBadRequest {
		t.Errorf("with another state: got status %d, want 400", got)
	}
	for _, incomplete := range []attempt{{State: "s", Nonce: "", Verifier: "v", Next: "/"}, {State: "s", Nonce: "n", Verifier: "", Next: "/"}} {
		encoded, err := json.Marshal(incomplete)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/auth/callback?code=c&state=s", nil)
		r.AddCookie(a.cookie("signin", base64.RawURLEncoding.EncodeToString(encoded), time.Minute))
		if _, err := a.readAttempt(r); err == nil {
			t.Errorf("accepted the cookie %+v", incomplete)
		}
	}
}

func TestSignInAndOut(t *testing.T) {
	p := newProvider(t)
	database := testdb.New(t)
	a := p.auth(database)

	signIn := func(cookies []*http.Cookie) (*http.Cookie, string) {
		t.Helper()
		started := visit(a, "GET", "/auth/login?next=/items", cookies)
		location, err := url.Parse(started.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		p.idToken["nonce"] = location.Query().Get("nonce")
		done := visit(a, "GET", "/auth/callback?code=c&state="+location.Query().Get("state"), append(cookies, started.Cookies()...))
		for _, cookie := range done.Cookies() {
			if cookie.Name == "__Host-session" && cookie.Value != "" {
				if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
					t.Errorf("the session cookie is not protected: %v", cookie)
				}
				return cookie, done.Header.Get("Location")
			}
		}
		t.Fatalf("no session cookie, status %d", done.StatusCode)
		return nil, ""
	}
	user := func(cookie *http.Cookie) (users.Actor, bool) {
		t.Helper()
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(cookie)
		ctx, err := a.Identify(r)
		if err != nil {
			t.Fatal(err)
		}
		return users.ActorFrom(ctx)
	}

	p.idToken["groups"] = []string{"admins"}
	first, next := signIn(nil)
	if next != "/items" {
		t.Errorf("got redirect to %q, want /items", next)
	}
	if actor, ok := user(first); !ok || !actor.IsAdmin() {
		t.Errorf("got %+v, want a signed-in administrator", actor)
	}

	// The provider takes the admin group away. Older sessions lose the rights too.
	p.idToken["groups"] = []string{"staff"}
	second, _ := signIn(nil)
	for _, cookie := range []*http.Cookie{first, second} {
		if actor, ok := user(cookie); !ok || actor.IsAdmin() {
			t.Errorf("got %+v, want a signed-in user without admin rights", actor)
		}
	}

	third, _ := signIn([]*http.Cookie{second})
	if _, ok := user(second); ok {
		t.Error("signing in again did not end the previous session of this browser")
	}
	visit(a, "POST", "/auth/logout", []*http.Cookie{third})
	if _, ok := user(third); ok {
		t.Error("the session still works after signing out")
	}
	actor, _ := user(first)
	revoke := func(tx db.Tx) (int64, error) { return DeleteUserSessions(t.Context(), tx, actor.UserID) }
	if _, err := db.InCore(t.Context(), database, revoke); err != nil {
		t.Fatal(err)
	}
	if _, ok := user(first); ok {
		t.Error("the session still works after revoking all sessions")
	}
}

// Somebody new clicks twice. Both sign-ins are the same person, with one team.
func TestFirstSignInTwiceAtTheSameMoment(t *testing.T) {
	database := testdb.New(t)
	var both sync.WaitGroup
	var found [6]uuid.UUID
	for i := range found {
		both.Go(func() {
			user, err := db.InCore(t.Context(), database, func(tx db.Tx) (users.Actor, error) {
				return users.SaveSignIn(t.Context(), tx, users.Identity{
					Issuer: "i", Subject: "s", Email: "a@example.com", EmailVerified: new(true), Name: "A", IsAdmin: false,
				}, teams.Welcome{})
			})
			if err != nil {
				t.Error(err)
			}
			found[i] = user.UserID
		})
	}
	both.Wait()
	for _, id := range found {
		if id != found[0] {
			t.Fatalf("got users %v, want one", found)
		}
	}
}

func TestExpiredSession(t *testing.T) {
	database := testdb.New(t)
	user := testdb.NewUser(t, database, "user", false)
	_, err := db.InCore(t.Context(), database, func(tx db.Tx) (struct{}, error) {
		token, err := CreateSession(t.Context(), tx, user.UserID, 0)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := sessionUser(t.Context(), tx, token); err != db.ErrNotFound {
			t.Errorf("got error %v, want ErrNotFound", err)
		}
		if count, err := deleteExpiredSessions(t.Context(), tx); err != nil || count != 1 {
			t.Errorf("got %d deleted sessions and error %v, want 1", count, err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSafePath(t *testing.T) {
	for next, want := range map[string]string{
		"/items?a=b": "/items?a=b", "": "/", "items": "/", "https://evil.example": "/", "//evil.example": "/",
		"/\\evil.example": "/", "/\t/evil.example": "/", "javascript:alert(1)": "/", "/auth/login": "/", "/x/../auth/login": "/", "/%61uth/login": "/", "/auth": "/",
		"/.//evil.example": "/", "/x/..//evil.example": "/", "/authors": "/authors",
	} {
		if got := safePath(next); got != want {
			t.Errorf("safePath(%q) = %q, want %q", next, got, want)
		}
	}
}
