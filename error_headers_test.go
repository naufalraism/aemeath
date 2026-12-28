package aemeath_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A handler that sets the headers of its answer and then fails: the error has
// a body of its own.
func TestErrorDoesNotKeepTheHeadersOfTheAnswer(t *testing.T) {
	fail := func(cache string, err error) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			h := c.W.Header()
			h.Set("Content-Length", "5")
			h.Set("Content-Encoding", "br")
			h.Set("ETag", `"v1"`)
			h.Set("Last-Modified", "Mon, 28 Dec 2026 00:00:00 GMT")
			h.Set("Cache-Control", cache)
			h.Set("X-Mine", "stays")
			return err
		}
	}
	app := aemeath.New()
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		c.W.Header().Set("ETag", `"v1"`)
		return aemeath.NewError(http.StatusNotModified, "")
	})
	if w := fetch(app, "/"); w.Code != http.StatusNotModified || w.Header().Get("ETag") != `"v1"` {
		t.Errorf("a 304 returned as an error: %d %v", w.Code, w.Header())
	}
	const public = "public, max-age=31536000, immutable"
	for _, custom := range []bool{false, true} {
		app := aemeath.New()
		if custom {
			app.OnError(func(c *aemeath.Ctx, err error) {
				c.W.WriteHeader(aemeath.AsHTTPError(err).Code)
				_, _ = io.WriteString(c.W, `{"error":"mine"}`)
			})
		}
		app.Handle("GET", "/500", fail(public, errors.New("the disk is gone")))
		app.Handle("GET", "/404", fail(public, aemeath.NotFound("no such picture")))
		app.Handle("GET", "/private", fail("private, No-Store", errors.New("the disk is gone")))
		srv := httptest.NewServer(app)
		defer srv.Close()
		for path, cache := range map[string]string{"/500": "", "/404": public, "/private": "private, No-Store"} {
			res, err := http.Get(srv.URL + path)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if err != nil || !strings.Contains(string(body), `"error":`) {
				t.Errorf("custom %v %s: %q %v", custom, path, body, err)
			}
			h := res.Header
			if h.Get("Content-Encoding")+h.Get("ETag")+h.Get("Last-Modified") != "" || h.Get("Cache-Control") != cache || h.Get("X-Mine") != "stays" {
				t.Errorf("custom %v %s: %v", custom, path, h)
			}
		}
	}
}
