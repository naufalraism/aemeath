package aemeath_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

type brokenStore struct{}

func (brokenStore) Load(context.Context, string) (map[string]any, bool, error) {
	return nil, false, nil
}
func (brokenStore) Save(context.Context, string, map[string]any, time.Duration) error {
	return errors.New("down")
}
func (brokenStore) Delete(context.Context, string) error { return nil }

// Every 500 that takes the place of an answer goes out without the headers of
// that answer: a cut off body, or an error that a proxy kept for an hour.
func TestEvery500DropsTheHeadersOfTheAnswer(t *testing.T) {
	answer := func(c *aemeath.Ctx) {
		h := c.W.Header()
		h.Set("Cache-Control", "public, max-age=3600")
		h.Set("ETag", `"v1"`)
		h.Set("Last-Modified", "Mon, 28 Dec 2026 00:00:00 GMT")
		h.Set("Content-Length", "3")
		h.Set("X-Own", "stays")
	}
	app := aemeath.New()
	app.Handle("GET", "/json", func(c *aemeath.Ctx) error {
		answer(c)
		return c.JSON(200, func() {}) // has no JSON
	})
	app.Handle("GET", "/status", func(c *aemeath.Ctx) error {
		answer(c)
		return aemeath.NewError(0, "no status")
	})
	g := app.Group("/s", session.Middleware(session.Config{Store: brokenStore{}, Insecure: true}))
	g.Handle("GET", "/save", func(c *aemeath.Ctx) error {
		session.From(c).Set("a", 1)
		answer(c)
		return c.Text(200, "abc")
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	for _, path := range []string{"/json", "/status", "/s/save"} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 500 || err != nil || string(body) != `{"error":"internal server error"}`+"\n" {
			t.Errorf("%s: %d %q %v", path, res.StatusCode, body, err)
		}
		for _, name := range []string{"Cache-Control", "ETag", "Last-Modified"} {
			if v := res.Header.Get(name); v != "" {
				t.Errorf("%s: %s: %s", path, name, v)
			}
		}
		if res.Header.Get("X-Own") != "stays" {
			t.Errorf("%s lost a header that is not about the body", path)
		}
	}
}
