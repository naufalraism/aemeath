package oauth2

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

	xoauth2 "golang.org/x/oauth2"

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

func TestALoginFromBeginToEnd(t *testing.T) {
	for _, pkce := range []bool{true, false} {
		var form url.Values
		var left time.Duration
		info := `{"id":7}`
		hc, closed := answers(30*time.Second, func(r *http.Request) string {
			if r.URL.Path == "/token" {
				_ = r.ParseForm()
				form = r.PostForm
				at, _ := r.Context().Deadline()
				left = time.Until(at)
				return `{"access_token":"t","token_type":"bearer"}`
			}
			return info
		})
		p := New(Config{Name: "x", UserInfoURL: "https://p.example/user", HTTPClient: hc, DisablePKCE: !pkce,
			OAuth2: &xoauth2.Config{ClientID: "c", Endpoint: xoauth2.Endpoint{AuthURL: "https://p.example/auth", TokenURL: "https://p.example/token"}}})
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(session.Middleware(session.Config{Store: &keeping{map[string]map[string]any{}}}))
		app.Handle("GET", "/begin", p.Begin)
		var login *Login
		var err error
		app.Handle("GET", "/end", func(c *aemeath.Ctx) error { login, err = p.Complete(c); return err })
		run := func() {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", "/begin", nil))
			to, _ := url.Parse(w.Header().Get("Location"))
			r := httptest.NewRequest("GET", "/end?code=k&state="+to.Query().Get("state"), nil)
			for _, ck := range w.Result().Cookies() {
				r.AddCookie(ck)
			}
			app.ServeHTTP(httptest.NewRecorder(), r)
		}
		run()
		if err != nil || login == nil || login.User["id"] != 7.0 {
			t.Fatalf("PKCE %v: %+v %v", pkce, login, err)
		}
		if _, has := form["code_verifier"]; has != pkce {
			t.Errorf("PKCE %v: %v", pkce, form)
		}
		if left < 20*time.Second {
			t.Errorf("the client's own 30 s became %v", left)
		}
		if *closed != 2 {
			t.Errorf("%d answers were closed, of 2", *closed)
		}
		info = "{not JSON"
		if run(); err == nil || !strings.Contains(err.Error(), "failed to decode") {
			t.Errorf("a user info that is no JSON: %v", err)
		}
	}
}
