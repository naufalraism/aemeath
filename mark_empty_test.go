package aemeath

import (
	"net/http/httptest"
	"testing"
)

// c.MarkAuthenticatedAs(session.From(c).String("user")) without a check
// passes "" for every visitor who is not logged in, and logged them all in.
func TestMarkAuthenticatedAsNobody(t *testing.T) {
	for user, want := range map[string]int{"": 401, "ann": 200} {
		app := New()
		app.Use(func(next HandlerFunc) HandlerFunc {
			return func(c *Ctx) error { c.MarkAuthenticatedAs(user); return next(c) }
		})
		app.Handle("GET", "/", func(c *Ctx) error { return c.Text(200, c.AuthenticatedUser()) }, RequireAuth())
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != want {
			t.Errorf("MarkAuthenticatedAs(%q): %d, want %d", user, w.Code, want)
		}
	}

	// It takes nothing back either: a caller marked before stays marked.
	c := &Ctx{}
	c.MarkAuthenticatedAs("ann")
	c.MarkAuthenticatedAs("")
	if !c.Authenticated() || c.AuthenticatedUser() != "ann" {
		t.Errorf("after an empty name: authenticated %v as %q", c.Authenticated(), c.AuthenticatedUser())
	}
}
