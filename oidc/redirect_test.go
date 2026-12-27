package oidc_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oidc"
	"github.com/naufalraism/aemeath/session"
)

// Neither discovery nor the code exchange follows a redirect to http: the
// first would let anybody on the network choose the endpoints and keys, the
// second sends the client secret in the clear.
func TestNothingIsRedirectedToHTTP(t *testing.T) {
	got := ""
	plain := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got += r.Method + string(b)
	}))
	defer plain.Close()
	down := false // discovery itself redirects
	var tls *httptest.Server
	tls = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" || down {
			http.Redirect(w, r, plain.URL, http.StatusTemporaryRedirect)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": tls.URL, "authorization_endpoint": tls.URL + "/auth", "token_endpoint": tls.URL + "/token", "jwks_uri": tls.URL + "/jwks"})
	}))
	defer tls.Close()
	cfg := oidc.Config{Issuer: tls.URL, ClientID: "id", ClientSecret: "secret", RedirectURL: "https://app.example/cb", HTTPClient: tls.Client()}
	p, err := oidc.Discover(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/login", func(c *aemeath.Ctx) error { return p.Begin(c) })
	app.Handle("GET", "/cb", func(c *aemeath.Ctx) error { _, err := p.Complete(c); return err })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	to, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/cb?code=c&state="+to.Query().Get("state"), nil)
	r.AddCookie(w.Result().Cookies()[0])
	w = httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != 401 || got != "" {
		t.Errorf("the callback: %d, sent in the clear: %q", w.Code, got)
	}

	down = true
	if _, err := oidc.Discover(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "https to http") || got != "" {
		t.Errorf("discovery: %v, asked over http: %q", err, got)
	}
}
