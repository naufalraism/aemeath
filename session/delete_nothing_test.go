package session_test

import (
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// Deleting a key from a visitor who has no session made one, and set its
// cookie.
func TestDeletingNothingMakesNoSession(t *testing.T) {
	store := session.NewMemoryStore()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("GET", "/clear", func(c *aemeath.Ctx) error { session.From(c).Delete("cart"); return nil })
	app.Handle("GET", "/set", func(c *aemeath.Ctx) error {
		s := session.From(c)
		s.Set("cart", 1)
		s.Set("other", 2)
		s.Delete("cart")
		return nil
	})
	app.Handle("GET", "/cart", func(c *aemeath.Ctx) error {
		if _, ok := session.From(c).Get("cart"); ok {
			t.Error("the deleted key is still there")
		}
		return nil
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/clear", nil))
	if store.Len() != 0 || len(w.Result().Cookies()) != 0 {
		t.Errorf("%d sessions, cookies %v", store.Len(), w.Result().Cookies())
	}
	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/set", nil))
	r := httptest.NewRequest("GET", "/cart", nil)
	r.AddCookie(w.Result().Cookies()[0])
	app.ServeHTTP(httptest.NewRecorder(), r)
}
