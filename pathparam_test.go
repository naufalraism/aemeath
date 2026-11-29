package aemeath_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type userIDIn struct {
	ID string `path:"id"`
}

type tailIn struct {
	Rest string `path:"rest"`
}

// A path field whose name is not a wildcard of the route is never filled:
// every request saw "", and the OpenAPI document listed a parameter the URL
// does not have. It is refused when the route is registered.
func TestPathFieldMustNameAWildcard(t *testing.T) {
	panicMsg := func(f func()) (msg string) {
		defer func() { msg = fmt.Sprint(recover()) }()
		f()
		return ""
	}
	h := func(c *aemeath.Ctx, in userIDIn) (string, error) { return in.ID, nil }

	msg := panicMsg(func() { aemeath.GET(aemeath.New(), "/users/{userId}", h) })
	if !strings.Contains(msg, `path:"id"`) || !strings.Contains(msg, "/users/{userId}") {
		t.Errorf("want a panic naming the field and the route, got %q", msg)
	}
	if msg := panicMsg(func() { aemeath.GET(aemeath.New(), "/users", h) }); !strings.Contains(msg, `path:"id"`) {
		t.Errorf("a route without wildcards: want a panic, got %q", msg)
	}
	// An unclosed wildcard is a bad pattern: net/http's message, not a crash
	// in the check.
	if msg := panicMsg(func() { aemeath.GET(aemeath.New(), "/users/{id", h) }); strings.Contains(msg, "runtime error") || msg == "<nil>" {
		t.Errorf("unclosed wildcard: got %q", msg)
	}
	g := aemeath.New().Group("/teams/{id}")
	if msg := panicMsg(func() { aemeath.GET(g, "/members", h) }); msg != "<nil>" {
		t.Errorf("a wildcard in the group prefix counts: got panic %q", msg)
	}
	app := aemeath.New()
	if msg := panicMsg(func() {
		aemeath.GET(app, "/users/{id}", h)
		aemeath.GET(app, "/files/{rest...}", func(c *aemeath.Ctx, in tailIn) (string, error) { return in.Rest, nil })
		aemeath.GET(app, "/u/{id}/{$}", h)
	}); msg != "<nil>" {
		t.Errorf("valid routes panicked: %q", msg)
	}
}
