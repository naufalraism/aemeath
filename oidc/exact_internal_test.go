package oidc

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

func TestWhatAProviderSaysIsCleaned(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "access_denied": "access_denied", " ~": " ~", "\x1f\x20\x7e\x7f\u00e9": "? ~??",
		strings.Repeat("a", 64): strings.Repeat("a", 64), strings.Repeat("a", 65): strings.Repeat("a", 64),
	} {
		if got := sanitize(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// keeping is a store that gives back what it got, not what JSON makes of it.
type keeping struct{ m map[string]map[string]any }

func (k *keeping) Load(_ context.Context, id string) (map[string]any, bool, error) {
	d, ok := k.m[id]
	return maps.Clone(d), ok, nil
}

func (k *keeping) Save(_ context.Context, id string, d map[string]any, _ time.Duration) error {
	k.m[id] = maps.Clone(d)
	return nil
}
func (k *keeping) Delete(_ context.Context, id string) error { delete(k.m, id); return nil }

type closer struct {
	io.Reader
	closed *int
}

func (c closer) Close() error { *c.closed++; return nil }

type answering func(*http.Request) string

// answers returns a client whose requests are answered by f, and the number of
// answers that were closed.
func answers(timeout time.Duration, f answering) (*http.Client, *int) {
	closed := new(int)
	return &http.Client{Timeout: timeout, Transport: tripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: closer{strings.NewReader(f(r)), closed}, Request: r}, nil
	})}, closed
}

type tripper func(*http.Request) (*http.Response, error)

func (f tripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWhatDiscoverMakes(t *testing.T) {
	hc, closed := answers(time.Second, func(r *http.Request) string {
		if r.URL.Path == "/token" {
			return `{"access_token":"t","token_type":"bearer"}`
		}
		return `{"issuer":"https://p.example","authorization_endpoint":"https://p.example/auth","token_endpoint":"https://p.example/token","jwks_uri":"https://p.example/keys"}`
	})
	for leeway, want := range map[time.Duration]time.Duration{0: time.Minute, -1: time.Minute, 5 * time.Minute: 5 * time.Minute} {
		p, err := Discover(t.Context(), Config{Issuer: "https://p.example", ClientID: "c", RedirectURL: "https://app.example/cb", HTTPClient: hc, Leeway: leeway})
		if err != nil || p.cfg.Leeway != want || p.cfg.MaxLoginAge != 10*time.Minute {
			t.Fatalf("%v: %+v %v", leeway, p, err)
		}
	}
	if *closed != 3 {
		t.Errorf("%d answers were closed, of 3", *closed)
	}

	p, _ := Discover(t.Context(), Config{Issuer: "https://p.example", ClientID: "c", RedirectURL: "https://app.example/cb", HTTPClient: hc})
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(session.Middleware(session.Config{Store: &keeping{map[string]map[string]any{}}, TTL: 48 * time.Hour}))
	app.Handle("GET", "/cart", func(c *aemeath.Ctx) error { session.From(c).Set("cart", 1); return nil })
	app.Handle("GET", "/begin", p.Begin)
	var err error
	app.Handle("GET", "/end", func(c *aemeath.Ctx) error { _, err = p.Complete(c); return err })
	var cookies []*http.Cookie
	ask := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		for _, ck := range cookies {
			r.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		cookies = w.Result().Cookies()
		return w
	}
	ask("/cart")
	w := ask("/begin")
	if len(cookies) != 1 || cookies[0].MaxAge != 48*3600 {
		t.Fatalf("a session with a cart was cut to the time of a login: %v", cookies)
	}
	to, _ := url.Parse(w.Header().Get("Location"))
	if ask("/end?code=k&state=" + to.Query().Get("state")); err == nil || !strings.Contains(err.Error(), "no id_token") {
		t.Errorf("a store that keeps an int64 as it is: %v", err)
	}
	cookies = nil
	if ask("/begin"); len(cookies) != 1 || cookies[0].MaxAge != 600 {
		t.Errorf("a new visitor: %v", cookies)
	}
	if a, b := random(24), random(24); a == b || len(a) != 32 {
		t.Errorf("%s %s", a, b)
	}
}
