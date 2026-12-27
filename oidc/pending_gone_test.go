package oidc_test

import (
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oidc"
	"github.com/naufalraism/aemeath/session"
)

// The session that holds a login in progress may go while the provider is
// asked: it gives way when the store is full, it expires, or its user is
// logged out everywhere. The login has succeeded all the same, and what the
// old session held does not come back with it.
func TestALoginOutlivesThePendingSession(t *testing.T) {
	for name, gone := range map[string]func(*testing.T, *aemeath.App, *session.MemoryStore){
		"store full": func(t *testing.T, app *aemeath.App, _ *session.MemoryStore) {
			for range 50 {
				app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/login", nil))
			}
		},
		"logged out everywhere": func(t *testing.T, _ *aemeath.App, store *session.MemoryStore) {
			if err := session.LogoutUser(t.Context(), store, "user", "old"); err != nil {
				t.Error(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newIdP(t)
			p, err := oidc.Discover(t.Context(), oidc.Config{Issuer: f.srv.URL, ClientID: clientID, ClientSecret: "s", RedirectURL: "http://localhost/cb"})
			if err != nil {
				t.Fatal(err)
			}
			store := session.NewMemoryStore().WithMaxSessions(3)
			app := aemeath.New()
			app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
			app.Handle("GET", "/login", func(c *aemeath.Ctx) error { return p.Begin(c) })
			app.Handle("GET", "/old", func(c *aemeath.Ctx) error {
				s := session.From(c)
				if err := s.Login(c.Context(), "user", "old"); err != nil {
					return err
				}
				s.Set("role", "admin")
				return p.Begin(c)
			})
			app.Handle("GET", "/cb", func(c *aemeath.Ctx) error {
				id, err := p.Complete(c)
				if err != nil {
					return err
				}
				if name == "store full" {
					session.From(c).Set("user", id.Subject) // stays without Login too
					return nil
				}
				if role := session.From(c).String("role") + session.From(c).String("user"); role != "" {
					t.Errorf("the ended session is back: %q", role)
				}
				return session.From(c).Login(c.Context(), "user", id.Subject)
			})
			app.Handle("GET", "/me", func(c *aemeath.Ctx) error {
				return c.Text(200, session.From(c).String("user")+"|"+session.From(c).String("role"))
			})
			path := "/login"
			if name == "logged out everywhere" {
				path = "/old"
			}
			ck, state := f.loginAt(t, app, path)
			f.tamper = func(map[string]any) { gone(t, app, store) }
			w := callback(app, ck, "code=abc&state="+state)
			if w.Code != 200 || len(w.Result().Cookies()) == 0 {
				t.Fatalf("the login succeeded at the provider and got %d %s", w.Code, w.Body)
			}
			r := httptest.NewRequest("GET", "/me", nil)
			r.AddCookie(w.Result().Cookies()[0])
			me := httptest.NewRecorder()
			app.ServeHTTP(me, r)
			if me.Body.String() != "user-123|" {
				t.Errorf("after the login: %q, want %q", me.Body.String(), "user-123|")
			}
		})
	}
}
