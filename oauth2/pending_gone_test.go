package oauth2_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oauth2"
	"github.com/naufalraism/aemeath/session"
)

// The session of a login in progress gives way when the store is full. The
// provider has let the visitor in all the same.
func TestALoginOutlivesThePendingSession(t *testing.T) {
	prov := newPKCEProvider(t)
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore().WithMaxSessions(3), Insecure: true}))
	gh := prov.plugin("gh", func(c *oauth2.Config) {
		c.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			for range 50 {
				app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/login", nil))
			}
			return http.DefaultTransport.RoundTrip(r)
		})}
	})
	app.Handle("GET", "/login", func(c *aemeath.Ctx) error { return gh.Begin(c) })
	app.Handle("GET", "/callback", func(c *aemeath.Ctx) error {
		login, err := gh.Complete(c)
		if err != nil {
			return err
		}
		return session.From(c).Login(c.Context(), "github_id", login.User["id"])
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	to, _ := url.Parse(w.Header().Get("Location"))
	r := httptest.NewRequest("GET", "/callback?code=good-code&state="+url.QueryEscape(to.Query().Get("state")), nil)
	r.AddCookie(w.Result().Cookies()[0])
	w = httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != 200 || len(w.Result().Cookies()) == 0 {
		t.Fatalf("the login succeeded at the provider and got %d %s", w.Code, w.Body)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
