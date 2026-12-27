package session_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// Logging in as somebody else, without a logout in between, kept everything
// the first user had in the session: after an administrator, the next one to
// log in at that browser was an administrator too.
func TestLoginAsAnotherUserDropsTheFirstOnesData(t *testing.T) {
	app, _, _ := slowApp(session.NewMemoryStore())
	// A login written with Set alone, as in an older app.
	app.Handle("POST", "/plain", func(c *aemeath.Ctx) error { session.From(c).Set("user", "root"); return nil })
	app.Handle("POST", "/number/{id}", func(c *aemeath.Ctx) error {
		return session.From(c).Login(c.Context(), "id", 7)
	})

	t.Run("a visitor keeps the cart", func(t *testing.T) {
		v := &visitor{app: app}
		v.do("POST", "/set/cart")
		v.do("POST", "/login/ann")
		v.want(t, "ann", "cart", "yes")
	})
	t.Run("the same user again", func(t *testing.T) {
		v := &visitor{app: app}
		v.do("POST", "/login/ann")
		v.do("POST", "/set/role")
		v.do("POST", "/login/ann")
		v.want(t, "ann", "role", "yes")
		v.do("POST", "/number/7") // logged in with another key: not known to be ann
		v.want(t, "7", "role", "")
		v.do("POST", "/set/role")
		v.do("POST", "/number/7") // stored as 7, read back as float64
		v.want(t, "7", "role", "yes")
	})
	for _, first := range []string{"/login/root", "/plain"} {
		t.Run("another user after "+first, func(t *testing.T) {
			v := &visitor{app: app}
			v.do("POST", first)
			v.do("POST", "/set/role")
			v.do("POST", "/login/bob")
			v.want(t, "bob", "user", "bob")
			v.want(t, "bob", "role", "")
		})
	}
}
