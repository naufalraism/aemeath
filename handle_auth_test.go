package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// markFromHeader stands in for a login.
func markFromHeader(next aemeath.HandlerFunc) aemeath.HandlerFunc {
	return func(c *aemeath.Ctx) error {
		if c.R.Header.Get("X-Test-Login") != "" {
			c.MarkAuthenticated()
		}
		return next(c)
	}
}

// Plain routes (server-sent events, downloads, docs) took no RequireAuth, so
// each handler had to check the login itself, and a group that required a
// login did not protect them.
func TestPlainRoutesCanRequireALogin(t *testing.T) {
	ran := 0
	ok := func(c *aemeath.Ctx) error { ran++; return c.Text(200, "secret") }
	app := aemeath.New()
	app.Use(markFromHeader)
	app.Handle("GET", "/open", ok)
	app.Handle("GET", "/closed", ok, aemeath.RequireAuth())

	private := app.Group("/private")
	private.Handle("GET", "/before", ok) // options apply to routes registered afterwards
	private.Options(aemeath.RequireAuth(), aemeath.Tags("Private"))
	private.Handle("GET", "/plain", ok)
	private.EnableDocs(aemeath.Info{Title: "t"})
	private.EnableClient()
	private.Group("/sub").Handle("GET", "/plain", ok)

	// The group's own middleware may be the one that logs in.
	late := app.Group("/late", func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error { c.MarkAuthenticated(); return next(c) }
	})
	late.Handle("GET", "/x", ok, aemeath.RequireAuth())

	get := func(path string, login bool) int {
		r := httptest.NewRequest("GET", path, nil)
		if login {
			r.Header.Set("X-Test-Login", "yes")
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code
	}
	for path, want := range map[string]int{
		"/open": 200, "/private/before": 200, "/late/x": 200,
		"/closed": 401, "/private/plain": 401, "/private/sub/plain": 401,
		"/private/docs": 401, "/private/openapi.json": 401, "/private/client.ts": 401,
	} {
		if got := get(path, false); got != want {
			t.Errorf("%s without a login: %d, want %d", path, got, want)
		}
		if got := get(path, true); got != 200 {
			t.Errorf("%s with a login: %d, want 200", path, got)
		}
	}
	if ran != 3+6 { // three open ones, then six with a login
		t.Errorf("the handlers ran %d times, want 9: one ran for a refused visitor", ran)
	}
}

// An option that a plain route cannot use is refused, not ignored.
func TestPlainRoutesRefuseOtherOptions(t *testing.T) {
	for name, opt := range map[string]aemeath.RouteOption{
		"Summary": aemeath.Summary("x"), "Description": aemeath.Description("x"), "Tags": aemeath.Tags("x"),
		"Status": aemeath.Status(201), "OperationID": aemeath.OperationID("x"), "Deprecated": aemeath.Deprecated(),
	} {
		func() {
			defer func() {
				if msg, _ := recover().(string); !strings.Contains(msg, "only takes RequireAuth") {
					t.Errorf("%s: panic %q", name, msg)
				}
			}()
			aemeath.New().Handle("GET", "/x", func(*aemeath.Ctx) error { return nil }, aemeath.RequireAuth(), opt)
		}()
	}
}
