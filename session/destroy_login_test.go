package session_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// Destroy and then Login in one request, to switch users: Login returned no
// error, and the visitor was not logged in.
func TestLoginAfterDestroy(t *testing.T) {
	store := session.NewMemoryStore()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store}))
	app.Handle("GET", "/login", func(c *aemeath.Ctx) error {
		s := session.From(c)
		if c.Query("destroy") != "" {
			s.Destroy()
		}
		if err := s.Login(c.Context(), "user", c.Query("as")); err != nil {
			return err
		}
		if as := c.Query("as"); as == "ann" {
			s.Set("cart", "ann's things")
		}
		return nil
	})
	app.Handle("GET", "/me", func(c *aemeath.Ctx) error {
		s := session.From(c)
		return c.Text(200, fmt.Sprintf("%s|%s", s.String("user"), s.String("cart")))
	})
	app.Handle("GET", "/logout", func(c *aemeath.Ctx) error {
		s := session.From(c)
		s.Destroy()
		s.Set("user", "ghost") // only Login brings a session back
		return nil
	})
	me := func(ck *http.Cookie) string { w, _ := call(app, "/me", ck); return w.Body.String() }

	_, ann := call(app, "/login?as=ann", nil)
	_, bob := call(app, "/login?as=bob&destroy=1", ann)
	if got := me(bob); got != "bob|" {
		t.Errorf("after Destroy and Login: %q, want bob without ann's things", got)
	}
	if got := me(ann); got != "|" {
		t.Errorf("the destroyed session still works: %q", got)
	}
	if n := store.Len(); n != 1 {
		t.Errorf("%d sessions stored, want 1", n)
	}
	call(app, "/logout", bob)
	if got := me(bob); got != "|" {
		t.Errorf("after a logout: %q", got)
	}
}
