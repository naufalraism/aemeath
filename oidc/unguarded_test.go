package oidc_test

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oidc"
	"github.com/naufalraism/aemeath/session"
)

// What Begin asks the provider for, and how long its session lives.
func TestBeginAsksForTheScopesOnce(t *testing.T) {
	f := newIdP(t)
	for _, c := range []struct {
		scopes []string
		want   string
	}{{nil, "openid profile email"}, {[]string{"email", "openid", "email", "groups"}, "openid email groups"}} {
		p, err := oidc.Discover(t.Context(), oidc.Config{Issuer: f.srv.URL, ClientID: clientID, RedirectURL: "http://localhost/cb", Scopes: c.scopes, MaxLoginAge: 7 * time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
		app.Handle("GET", "/login", func(c *aemeath.Ctx) error { return p.Begin(c) })
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
		to, _ := url.Parse(w.Header().Get("Location"))
		if got := to.Query().Get("scope"); got != c.want {
			t.Errorf("scopes %v: asked for %q, want %q", c.scopes, got, c.want)
		}
		if ck := w.Result().Cookies()[0]; ck.MaxAge != 7*60 {
			t.Errorf("the session of a login in progress lasts %d s, want MaxLoginAge", ck.MaxAge)
		}
	}
}

// Claims as providers send them: a verified address as text, several
// audiences, a clock that is a little ahead.
func TestClaimsOfRealProviders(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(map[string]any)
		code int
		body string
	}{
		"verified as text":           {func(m map[string]any) { m["email_verified"] = "true" }, 200, `"verified":true`},
		"not verified, as text":      {func(m map[string]any) { m["email_verified"] = "false" }, 200, `"verified":false`},
		"one audience in a list":     {func(m map[string]any) { m["aud"] = []string{clientID} }, 200, `"sub":"user-123"`},
		"several audiences, for us":  {func(m map[string]any) { m["aud"] = []string{clientID, "x"}; m["azp"] = clientID }, 200, `"sub":"user-123"`},
		"several audiences, for x":   {func(m map[string]any) { m["aud"] = []string{clientID, "x"}; m["azp"] = "x" }, 401, "azp"},
		"several audiences, no word": {func(m map[string]any) { m["aud"] = []string{clientID, "x"} }, 401, "azp"},
		"30 seconds late":            {func(m map[string]any) { m["exp"] = time.Now().Add(-30 * time.Second).Unix() }, 200, `"sub":"user-123"`},
		"two minutes late":           {func(m map[string]any) { m["exp"] = time.Now().Add(-2 * time.Minute).Unix() }, 401, ""},
	} {
		f := newIdP(t)
		f.tamper = c.edit
		app, _ := f.app(t)
		ck, state := f.login(t, app)
		w := callback(app, ck, "code=abc&state="+state)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s: %d %s, want %d with %q", name, w.Code, w.Body, c.code, c.body)
		}
	}
}
