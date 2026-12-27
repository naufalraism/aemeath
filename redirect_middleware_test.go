package aemeath_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// The redirects of the router (//x/ and /a/../x/ to /x/, /x to /x/) were
// answered before any middleware ran: not logged, not limited, without the
// security headers.
func TestRouterRedirectsPassTheMiddlewares(t *testing.T) {
	const limit = 4
	app := aemeath.New()
	calls := 0
	app.Use(aemeath.SecurityHeaders(), func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error { calls++; return next(c) }
	}, aemeath.RateLimiter(limit, time.Hour))
	app.Handle("GET", "/x/", func(c *aemeath.Ctx) error { return c.Text(200, "x") })
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path, r.RequestURI = path, path
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	for i, path := range []string{"/x", "//x/", "/a/../x/", "/x/./"} {
		w := get(path)
		if w.Code < 301 || w.Code > 308 || w.Header().Get("Location") != "/x/" {
			t.Errorf("%s: %d to %q, want a redirect to /x/", path, w.Code, w.Header().Get("Location"))
		}
		if w.Header().Get("X-Frame-Options") != "DENY" || calls != i+1 {
			t.Errorf("%s: answered without the middlewares (%d calls)", path, calls)
		}
	}
	if w := get("//x/"); w.Code != 429 {
		t.Errorf("a redirect over the limit: %d, want 429", w.Code)
	}
	if calls != limit+1 {
		t.Errorf("%d calls for %d requests", calls, limit+1)
	}
}
