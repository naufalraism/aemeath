package oauth2_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	xoauth2 "golang.org/x/oauth2"

	"github.com/naufalraism/aemeath/oauth2"
)

func TestProviderURLsMustBeHTTPS(t *testing.T) {
	const bad = "http://id.example.com/x"
	good := oauth2.Config{Name: "x", UserInfoURL: "https://id.example.com/u"}
	ep := xoauth2.Endpoint{AuthURL: "https://id.example.com/a", TokenURL: "https://id.example.com/t"}
	for field, change := range map[string]func(*oauth2.Config, *xoauth2.Endpoint){
		"UserInfoURL": func(c *oauth2.Config, _ *xoauth2.Endpoint) { c.UserInfoURL = bad },
		"AuthURL":     func(_ *oauth2.Config, e *xoauth2.Endpoint) { e.AuthURL = bad },
		"TokenURL":    func(_ *oauth2.Config, e *xoauth2.Endpoint) { e.TokenURL = bad },
		"":            func(*oauth2.Config, *xoauth2.Endpoint) {},
	} {
		cfg, e := good, ep
		change(&cfg, &e)
		cfg.OAuth2 = &xoauth2.Config{ClientID: "id", Endpoint: e}
		if msg := panicOf(func() { oauth2.New(cfg) }); (msg == "") != (field == "") || !strings.Contains(msg, field) {
			t.Errorf("http in %q: panic %q", field, msg)
		}
	}
}

// A redirect of the token endpoint to http sent the client secret along.
func TestTheSecretIsNotRedirectedToHTTP(t *testing.T) {
	got := ""
	plain := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got += string(b) + r.Header.Get("Authorization")
	}))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL, http.StatusTemporaryRedirect)
	}))
	defer tls.Close()
	p := oauth2.New(oauth2.Config{Name: "x", UserInfoURL: tls.URL, HTTPClient: tls.Client(),
		OAuth2: &xoauth2.Config{ClientID: "id", ClientSecret: "secret", Endpoint: xoauth2.Endpoint{AuthURL: tls.URL, TokenURL: tls.URL}}})
	if _, err := p.Exchange(t.Context(), "code"); err == nil {
		t.Error("the exchange followed a redirect to http")
	}
	if _, err := p.UserInfo(t.Context(), &xoauth2.Token{AccessToken: "token"}); err == nil {
		t.Error("the user info request followed a redirect to http")
	}
	if got != "" {
		t.Errorf("sent in the clear: %q", got)
	}
}
