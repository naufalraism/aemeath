package session_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/session"
)

// Everybody may ask for a CSRF token, and each one is a session: 100,000
// requests, seconds of work, filled the store, and nobody could log in for 24
// hours.
func TestATokenFloodDoesNotStopLogins(t *testing.T) {
	const size = 50
	store := session.NewMemoryStore().WithMaxSessions(size)
	app, _, _ := slowApp(store)
	app.Handle("GET", "/token", func(c *aemeath.Ctx) error { return c.Text(200, csrf.Token(c)) })

	flood := func() {
		for range 3 * size {
			(&visitor{app: app}).do("GET", "/token")
		}
	}
	first := &visitor{app: app}
	first.do("POST", "/login/first")
	cart := &visitor{app: app}
	cart.do("GET", "/token") // has a token, then a cart: no longer without value
	cart.do("POST", "/set/cart")
	flood()
	ann := &visitor{app: app}
	ann.do("POST", "/login/ann")
	flood()

	first.want(t, "logged in before the flood", "user", "first")
	ann.want(t, "logged in during the flood", "user", "ann")
	cart.want(t, "a visitor with a cart", "cart", "yes")
	if n := store.Len(); n > size {
		t.Errorf("%d sessions, the cap is %d", n, size)
	}

	// Full of sessions that matter: the cap holds, and nobody is logged out.
	for range 3 * size {
		(&visitor{app: app}).do("POST", "/set/cart")
	}
	if n := store.Len(); n != size {
		t.Errorf("%d sessions, the cap is %d", n, size)
	}
	late := &visitor{app: app}
	late.do("POST", "/login/late")
	if late.sid != "" {
		t.Error("a login took the place of somebody's session")
	}
	first.want(t, "at the end", "user", "first")
	ann.want(t, "at the end", "user", "ann")
}
