package session_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// Two apps with cookies of their own share a store: the session of one, sent
// in the cookie of the other, was a login there.
func TestASessionBelongsToItsCookie(t *testing.T) {
	store := session.NewMemoryStore()
	build := func(name string) *aemeath.App {
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: store, Insecure: true, CookieName: name}))
		app.Handle("POST", "/login", func(c *aemeath.Ctx) error { return session.From(c).Login(c.Context(), "user_id", 7) })
		app.Handle("POST", "/set", func(c *aemeath.Ctx) error { session.From(c).Set("x", 1); return nil })
		app.Handle("GET", "/me", func(c *aemeath.Ctx) error { return c.JSON(200, session.From(c).Int("user_id")) })
		return app
	}
	shop, shop2, office := build("shop"), build("shop"), build("office")
	call := func(app *aemeath.App, method, path, name, id string) (string, string) {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: name, Value: id})
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			id = c.Value
		}
		return w.Body.String(), id
	}
	_, id := call(shop, "POST", "/login", "shop", "none")
	call(shop, "POST", "/set", "shop", id) // saved again, on top of what is stored
	if got, _ := call(office, "GET", "/me", "office", id); got != "0\n" {
		t.Errorf("a customer in the office is user %s", got)
	}
	if got, _ := call(shop2, "GET", "/me", "shop", id); got != "7\n" {
		t.Errorf("a second instance of the shop: user %s, want 7", got)
	}

	// Sessions from before the upgrade do not say, and keep working.
	const old = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := store.Save(t.Context(), old, map[string]any{"user_id": 7}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, _ := call(shop, "GET", "/me", "shop", old); got != "7\n" {
		t.Errorf("a session from before the upgrade: user %s, want 7", got)
	}
}
