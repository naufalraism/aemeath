package oidc_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/oidc"
)

// What Discover refuses before it asks anybody anything, and what it makes
// of the provider's methods.
func TestDiscoverChecksItsConfig(t *testing.T) {
	var methods any
	var srv *httptest.Server
	asked := 0
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL, "authorization_endpoint": srv.URL + "/a", "token_endpoint": srv.URL + "/t",
			"jwks_uri": srv.URL + "/j", "code_challenge_methods_supported": methods})
	}))
	defer srv.Close()
	good := oidc.Config{Issuer: srv.URL, ClientID: "c", RedirectURL: "http://localhost/cb"}
	for want, change := range map[string]func(*oidc.Config){
		"ClientID and RedirectURL are required":  func(c *oidc.Config) { c.ClientID = "" },
		"ClientID and RedirectURL are required ": func(c *oidc.Config) { c.RedirectURL = "" },
		"issuer:":                                func(c *oidc.Config) { c.Issuer = "http://login.example" },
		"redirect URL:":                          func(c *oidc.Config) { c.RedirectURL = "http://app.example/cb" },
	} {
		cfg := good
		change(&cfg)
		if _, err := oidc.Discover(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if asked != 0 {
		t.Errorf("asked the provider %d times with a config that cannot work", asked)
	}
	for _, c := range []struct {
		methods any
		ok      bool
	}{{[]string{"S256", "plain"}, true}, {[]string{"plain", "S256"}, true}, {[]string{"plain"}, false}, {nil, true}} {
		methods = c.methods
		if _, err := oidc.Discover(context.Background(), good); (err == nil) != c.ok {
			t.Errorf("methods %v: %v", c.methods, err)
		}
	}
}

// A client of the app's own without a timeout: the login works, with the
// limit the package sets.
func TestLoginWithAClientWithoutATimeout(t *testing.T) {
	f := newIdP(t)
	f.hc = &http.Client{}
	app, _ := f.app(t)
	ck, state := f.login(t, app)
	if w := callback(app, ck, "code=abc&state="+state); w.Code != 200 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// What the provider says about a failed login goes into the message, cut and
// without anything a terminal or a page would act on.
func TestTheProvidersErrorIsCleaned(t *testing.T) {
	f := newIdP(t)
	app, _ := f.app(t)
	for sent, want := range map[string]string{
		"access_denied":                "access_denied",
		"a%0Ab%1B%5B31m%7F~%C3%A9":     "a?b?[31m?~?",
		strings.Repeat("x", 64):        strings.Repeat("x", 64),
		strings.Repeat("y", 64) + "zz": strings.Repeat("y", 64),
	} {
		ck, state := f.login(t, app)
		w := callback(app, ck, "error="+sent+"&state="+state)
		if w.Code != 401 || !strings.Contains(w.Body.String(), want) || strings.Contains(w.Body.String(), "z") && strings.Contains(sent, "zz") {
			t.Errorf("%s: %d %s, want %q", sent, w.Code, w.Body, want)
		}
	}
}
