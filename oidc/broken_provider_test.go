package oidc_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oidc"
	"github.com/naufalraism/aemeath/session"
)

// A provider whose discovery document is not usable is refused at startup.
func TestDiscoveryOfABrokenProvider(t *testing.T) {
	var answer func(w http.ResponseWriter, url string)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { answer(w, srv.URL) }))
	defer srv.Close()
	doc := func(change map[string]any) func(http.ResponseWriter, string) {
		return func(w http.ResponseWriter, url string) {
			d := map[string]any{"issuer": url, "authorization_endpoint": url + "/auth", "token_endpoint": url + "/token", "jwks_uri": url + "/jwks"}
			for k, v := range change {
				d[k] = v
			}
			_ = json.NewEncoder(w).Encode(d)
		}
	}
	text := func(code int, s string) func(http.ResponseWriter, string) {
		return func(w http.ResponseWriter, _ string) { w.WriteHeader(code); _, _ = io.WriteString(w, s) }
	}
	for name, c := range map[string]struct {
		answer func(http.ResponseWriter, string)
		want   string // "" is accepted
	}{
		"whole":             {doc(nil), ""},
		"with S256":         {doc(map[string]any{"code_challenge_methods_supported": []string{"plain", "S256"}}), ""},
		"without S256":      {doc(map[string]any{"code_challenge_methods_supported": []string{"plain"}}), "does not support PKCE with S256"},
		"500":               {text(500, "{}"), "status 500"},
		"404":               {text(404, "not here"), "status 404"},
		"204":               {text(204, ""), "status 204"},
		"no JSON":           {text(200, "<html>"), "discovery document"},
		"empty":             {text(200, ""), "discovery document"},
		"{}":                {text(200, "{}"), "reports issuer"},
		"token over http":   {doc(map[string]any{"token_endpoint": "http://idp.example.com/token"}), "token_endpoint"},
		"keys over http":    {doc(map[string]any{"jwks_uri": "http://idp.example.com/jwks"}), "jwks_uri"},
		"login over http":   {doc(map[string]any{"authorization_endpoint": "http://idp.example.com/auth"}), "authorization_endpoint"},
		"no token endpoint": {doc(map[string]any{"token_endpoint": ""}), "token_endpoint"},
		"no keys":           {doc(map[string]any{"jwks_uri": nil}), "jwks_uri"},
		"javascript":        {doc(map[string]any{"authorization_endpoint": "javascript:alert(1)"}), "authorization_endpoint"},
		"endless": {func(w http.ResponseWriter, _ string) {
			_, _ = io.WriteString(w, `{"issuer":"`+strings.Repeat("a", 3<<20)+`"}`)
		}, "discovery document"},
	} {
		answer = c.answer
		_, err := oidc.Discover(context.Background(), oidc.Config{Issuer: srv.URL, ClientID: "c", RedirectURL: "http://127.0.0.1/cb"})
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	srv.Close()
	if _, err := oidc.Discover(context.Background(), oidc.Config{Issuer: srv.URL, ClientID: "c", RedirectURL: "http://127.0.0.1/cb"}); err == nil || !strings.Contains(err.Error(), "discovery failed") {
		t.Errorf("nobody there: %v", err)
	}
}

type noDelete struct{ session.Store }

func (noDelete) Delete(context.Context, string) error { return errors.New("the store is down") }

// A login ends in an error, and nobody is logged in, when the token has no ID
// token in it, or when the session cannot get its new id.
func TestALoginThatCannotEnd(t *testing.T) {
	f := newIdP(t)
	for name, c := range map[string]struct {
		idToken any
		store   session.Store
		code    int
		want    string
	}{
		"no id_token": {nil, session.NewMemoryStore(), 401, "no id_token"},
		"empty":       {"", session.NewMemoryStore(), 401, "no id_token"},
		"a number":    {7, session.NewMemoryStore(), 401, "no id_token"},
		"garbage":     {"a.b.c", session.NewMemoryStore(), 401, "invalid id_token"},
		"no renewal":  {"real", noDelete{session.NewMemoryStore()}, 500, "internal server error"},
	} {
		// The provider's own token endpoint, with another id_token.
		client := &http.Client{Timeout: 5 * time.Second, Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			res, err := http.DefaultTransport.RoundTrip(r)
			if err != nil || r.URL.Path != "/token" || c.idToken == "real" {
				return res, err
			}
			var body map[string]any
			_ = json.NewDecoder(res.Body).Decode(&body)
			_ = res.Body.Close()
			if body["id_token"] = c.idToken; c.idToken == nil {
				delete(body, "id_token")
			}
			b, _ := json.Marshal(body)
			res.Body, res.ContentLength = io.NopCloser(strings.NewReader(string(b))), int64(len(b))
			return res, nil
		})}
		p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: f.srv.URL, ClientID: clientID, ClientSecret: "s", RedirectURL: "http://localhost/cb", HTTPClient: client})
		if err != nil {
			t.Fatal(err)
		}
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(session.Middleware(session.Config{Store: c.store, Insecure: true}))
		app.Handle("GET", "/login", p.Begin)
		app.Handle("GET", "/cb", func(c *aemeath.Ctx) error {
			id, err := p.Complete(c)
			if err != nil {
				return err
			}
			return c.Text(200, id.Subject)
		})
		cookie, state := f.login(t, app)
		w := callback(app, cookie, "code=x&state="+state)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
