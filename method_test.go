package aemeath_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// HTTP methods are case-sensitive: a route registered as "get" never
// matches a GET request, which got 405 instead. Such a method is refused
// when the route is registered, for typed and plain routes alike.
func TestARouteWithAMethodNoClientSendsIsRefused(t *testing.T) {
	h := func(c *aemeath.Ctx, _ struct{}) (struct{}, error) { return struct{}{}, nil }
	for _, m := range []string{"get", "Post", "", " GET", "GET /x", "G\tET"} {
		msg := panicMessage(func() { aemeath.Route(aemeath.New(), m, "/x", h) })
		if !strings.Contains(msg, "method") {
			t.Errorf("Route(%q): panic %q, want one about the method", m, msg)
		}
		msg = panicMessage(func() { aemeath.New().Handle(m, "/x", func(c *aemeath.Ctx) error { return nil }) })
		if !strings.Contains(msg, "method") {
			t.Errorf("Handle(%q): panic %q, want one about the method", m, msg)
		}
		g := aemeath.New().Group("/api")
		msg = panicMessage(func() { g.Handle(m, "/x", func(c *aemeath.Ctx) error { return nil }) })
		if !strings.Contains(msg, "method") {
			t.Errorf("Group.Handle(%q): panic %q, want one about the method", m, msg)
		}
	}
	for _, m := range []string{"GET", "POST", "PROPFIND", "VERSION-CONTROL"} {
		if msg := panicMessage(func() { aemeath.Route(aemeath.New(), m, "/x", h) }); msg != "" {
			t.Errorf("Route(%q) refused: %s", m, msg)
		}
	}
}
