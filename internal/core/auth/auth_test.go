package auth

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
	"example.com/myapp/internal/core/testdb/provider"
	"example.com/myapp/internal/core/users"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type testProvider struct{ *provider.Provider }

func (p testProvider) auth(database *db.Database) *Auth {
	return New(config.Config{PublicURL: "https://app.example.com"}, Config{
		Issuer: p.URL, ClientID: "app", ClientSecret: "secret", Scopes: []string{"openid"},
		AdminClaim: "groups", AdminValue: "admins", SSO: true,
	}, teams.Welcome{}, database, nil)
}

var testStart = queries.SignInStart{Purpose: toSignIn, Nonce: "n", Verifier: "v"}

func TestIDTokenChecks(t *testing.T) {
	for name, test := range map[string]struct {
		change    func(p testProvider)
		wantError bool
		wantAdmin bool
	}{
		"normal user":              {func(testProvider) {}, false, false},
		"admin in a list":          {func(p testProvider) { p.IDToken["groups"] = []string{"staff", "admins"} }, false, true},
		"admin as one text":        {func(p testProvider) { p.IDToken["groups"] = "admins" }, false, true},
		"only part of the text":    {func(p testProvider) { p.IDToken["groups"] = "admins-emea" }, false, false},
		"admin only in user info":  {func(p testProvider) { delete(p.IDToken, "groups"); p.UserInfo["groups"] = []string{"admins"} }, false, true},
		"user info of someone":     {func(p testProvider) { delete(p.IDToken, "groups"); p.UserInfo["sub"] = "s2" }, true, false},
		"token for another app":    {func(p testProvider) { p.IDToken["aud"] = "other" }, true, false},
		"token of another issuer":  {func(p testProvider) { p.IDToken["iss"] = "https://evil.example" }, true, false},
		"expired token":            {func(p testProvider) { p.IDToken["exp"] = time.Now().Add(-time.Hour).Unix() }, true, false},
		"token of another sign-in": {func(p testProvider) { p.IDToken["nonce"] = "other" }, true, false},
		"token without nonce":      {func(p testProvider) { delete(p.IDToken, "nonce") }, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := testProvider{provider.New(t)}
			test.change(p)
			identity, _, err := p.auth(nil).sso.finish(t.Context(), testStart, "code")
			if (err != nil) != test.wantError {
				t.Fatalf("got error %v, want error: %v", err, test.wantError)
			}
			if identity.IsAdmin != test.wantAdmin {
				t.Errorf("got admin %v, want %v", identity.IsAdmin, test.wantAdmin)
			}
			if identity.EmailVerified != nil {
				t.Errorf("got %v about the address, want nothing", *identity.EmailVerified)
			}
			if p.Verifier != "v" {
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
			p := testProvider{provider.New(t)}
			maps.Copy(p.IDToken, test.idToken)
			maps.Copy(p.UserInfo, test.userInfo)
			identity, _, err := p.auth(nil).sso.finish(t.Context(), testStart, "code")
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
		p := testProvider{provider.New(t)}
		p.UserInfoStatus = http.StatusInternalServerError
		p.IDToken["email_verified"] = true
		delete(p.IDToken, missing)
		identity, _, err := p.auth(nil).sso.finish(t.Context(), testStart, "code")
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

// callback goes to the provider, and returns the address with which it sends the browser back.
func (p testProvider) callback(t *testing.T, started *http.Response) string {
	t.Helper()
	location, err := url.Parse(started.Header.Get("Location"))
	if err != nil || location.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("got redirect to %v, want the provider with PKCE", location)
	}
	p.IDToken["nonce"] = location.Query().Get("nonce")
	return "/auth/callback?code=c&state=" + location.Query().Get("state")
}

func TestCallbackNeedsTheBrowserThatStarted(t *testing.T) {
	p, database := testProvider{provider.New(t)}, testdb.New(t)
	a := p.auth(database)
	for name, test := range map[string]struct {
		first func(callback string, cookie *http.Cookie) *http.Response // before the real one
		want  int                                                       // of the real one
	}{
		"by another browser": {func(callback string, _ *http.Cookie) *http.Response {
			return visit(a, "GET", callback, nil)
		}, http.StatusSeeOther},
		"with another secret": {func(callback string, cookie *http.Cookie) *http.Response {
			return visit(a, "GET", callback, []*http.Cookie{{Name: cookie.Name, Value: cookie.Value + "x"}})
		}, http.StatusSeeOther},
		// A start works once, also when nothing came of it.
		"for another sign-in": {func(_ string, cookie *http.Cookie) *http.Response {
			return visit(a, "GET", "/auth/callback?code=c&state=other", []*http.Cookie{cookie})
		}, http.StatusBadRequest},
		"after a refusal": {func(callback string, cookie *http.Cookie) *http.Response {
			return visit(a, "GET", callback+"&error=access_denied", []*http.Cookie{cookie})
		}, http.StatusBadRequest},
		"after an answer that is not right": {func(callback string, cookie *http.Cookie) *http.Response {
			nonce := p.IDToken["nonce"]
			defer func() { p.IDToken["nonce"] = nonce }()
			p.IDToken["nonce"] = "other"
			return visit(a, "GET", callback, []*http.Cookie{cookie})
		}, http.StatusBadRequest},
		"too late": {func(_ string, _ *http.Cookie) *http.Response {
			_, err := db.InCore(t.Context(), database, func(tx db.Tx) (any, error) {
				return tx.Exec(t.Context(), "UPDATE sign_in_starts SET expires_at = now()")
			})
			if err != nil {
				t.Fatal(err)
			}
			return visit(a, "GET", "/auth/callback", nil)
		}, http.StatusBadRequest},
	} {
		started := visit(a, "GET", "/auth/login", nil)
		callback, cookie := p.callback(t, started), started.Cookies()[0]
		if got := test.first(callback, cookie).StatusCode; got < 400 {
			t.Errorf("%s: got status %d", name, got)
		}
		if got := visit(a, "GET", callback, []*http.Cookie{cookie}).StatusCode; got != test.want {
			t.Errorf("%s: then the browser that started got status %d, want %d", name, got, test.want)
		}
		if got := visit(a, "GET", callback, []*http.Cookie{cookie}).StatusCode; got != http.StatusBadRequest {
			t.Errorf("%s: a second time: got status %d, want 400", name, got)
		}
	}
}

// Everybody can make up a code, so only what is wrong with the app or the service may give an alert.
func TestCodeThatIsRefused(t *testing.T) {
	p := testProvider{provider.New(t)}
	a := p.auth(testdb.New(t))
	for refusal, want := range map[string]int{
		"invalid_grant": http.StatusBadRequest, "invalid_request": http.StatusBadRequest, "invalid_client": http.StatusBadGateway, "": http.StatusSeeOther,
	} {
		started := visit(a, "GET", "/auth/login", nil)
		callback := p.callback(t, started)
		p.Refusal = refusal
		if got := visit(a, "GET", callback, started.Cookies()).StatusCode; got != want {
			t.Errorf("%q: got status %d, want %d", refusal, got, want)
		}
	}
}

// Whatever a page says, it is text and never becomes a part of the page.
func TestPageOfAnErrorIsText(t *testing.T) {
	w := httptest.NewRecorder()
	New(config.Config{}, Config{}, teams.Welcome{}, nil, nil).fail(w, httptest.NewRequest("GET", "/", nil), http.StatusForbidden, "<script>", errWrongPassword)
	if strings.Contains(w.Body.String(), "<script>") {
		t.Errorf("got %s", w.Body)
	}
}

func TestSignInAndOut(t *testing.T) {
	p := testProvider{provider.New(t)}
	database := testdb.New(t)
	a := p.auth(database)

	signIn := func(cookies []*http.Cookie) (*http.Cookie, string) {
		t.Helper()
		started := visit(a, "GET", "/auth/login?next=/items", cookies)
		done := visit(a, "GET", p.callback(t, started), append(cookies, started.Cookies()...))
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

	p.IDToken["groups"] = []string{"admins"}
	first, next := signIn(nil)
	if next != "/items" {
		t.Errorf("got redirect to %q, want /items", next)
	}
	if actor, ok := user(first); !ok || !actor.IsAdmin() {
		t.Errorf("got %+v, want a signed-in administrator", actor)
	}

	// The provider takes the admin group away. Older sessions lose the rights too.
	p.IDToken["groups"] = []string{"staff"}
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
}

// Somebody new clicks twice. Both sign-ins are the same person, with one team.
func TestFirstSignInTwiceAtTheSameMoment(t *testing.T) {
	database := testdb.New(t)
	var both sync.WaitGroup
	var found [6]uuid.UUID
	for i := range found {
		both.Go(func() {
			user, err := db.InCore(t.Context(), database, func(tx db.Tx) (uuid.UUID, error) {
				return users.SaveSignIn(t.Context(), tx, users.Identity{
					Issuer: "i", Subject: "s", Email: "a@example.com", EmailVerified: new(true), Name: "A", IsAdmin: false,
				}, teams.Welcome{})
			})
			if err != nil {
				t.Error(err)
			}
			found[i] = user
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
		token, err := CreateSession(t.Context(), tx, user.UserID, 0, db.Now(), "")
		if err != nil {
			return struct{}{}, err
		}
		if _, err := New(config.Config{}, Config{}, teams.Welcome{}, database, nil).sessionUser(t.Context(), tx, token); err != db.ErrNotFound {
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
		"/" + strings.Repeat("a", 2047): "/" + strings.Repeat("a", 2047), "/" + strings.Repeat("a", 2048): "/",
	} {
		if got := safePath(next); got != want {
			t.Errorf("safePath(%q) = %q, want %q", next, got, want)
		}
	}
}
