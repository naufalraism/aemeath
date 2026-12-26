package aemeath

import (
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Recover before Gzip, the order of the guide and of new projects: the 500 of
// a panic was written into the buffer of a compressed response that nobody
// finished, so a browser got "200 OK" with an empty body.
func TestGzipPanicIsA500(t *testing.T) {
	big := strings.Repeat("x", 4096)
	orders := map[string][]Middleware{
		"Recover, Gzip": {Recover(), Gzip()},
		"Gzip, Recover": {Gzip(), Recover()},
	}
	handlers := map[string]HandlerFunc{
		"before writing": func(c *Ctx) error { panic("bug") },
		"after a short write": func(c *Ctx) error {
			_, _ = io.WriteString(c.W, "half")
			panic("bug")
		},
	}
	for order, mws := range orders {
		for name, h := range handlers {
			app := New()
			app.SetLogger(slog.New(slog.DiscardHandler))
			app.Use(mws...)
			app.Handle("GET", "/panic", h)
			app.Handle("GET", "/ok", func(c *Ctx) error { return c.Text(200, big) })
			srv := httptest.NewServer(app)
			get := func(path string) (*http.Response, string) {
				req, _ := http.NewRequest("GET", srv.URL+path, nil)
				req.Header.Set("Accept-Encoding", "gzip")
				res, err := http.DefaultTransport.RoundTrip(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = res.Body.Close() }()
				var body io.Reader = res.Body
				if res.Header.Get("Content-Encoding") == "gzip" {
					if body, err = gzip.NewReader(res.Body); err != nil {
						t.Fatal(err)
					}
				}
				b, err := io.ReadAll(body)
				if err != nil {
					t.Fatal(err)
				}
				return res, string(b)
			}
			if res, body := get("/panic"); res.StatusCode != 500 || strings.TrimSpace(body) != `{"error":"internal server error"}` {
				t.Errorf("%s, panic %s: %d %q, want the 500 as JSON", order, name, res.StatusCode, body)
			}
			if res, body := get("/ok"); res.StatusCode != 200 || body != big || res.Header.Get("Content-Encoding") != "gzip" {
				t.Errorf("%s: a normal response: %d, %d bytes, encoding %q", order, res.StatusCode, len(body), res.Header.Get("Content-Encoding"))
			}
			srv.Close()
		}
	}
}
