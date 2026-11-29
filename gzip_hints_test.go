package aemeath_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

func gzipServer(t *testing.T) *httptest.Server {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(strings.Repeat("hello world\n", 500)), 0o644); err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	app.Use(aemeath.Gzip())
	app.Handle("POST", "/hints", func(c *aemeath.Ctx) error {
		c.W.Header().Set("Link", "</app.css>; rel=preload; as=style")
		c.W.WriteHeader(http.StatusEarlyHints)
		return c.JSON(http.StatusCreated, map[string]string{"ok": strings.Repeat("y", 2000)})
	})
	app.Static("/s", dir)
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	return srv
}

func roundTrip(t *testing.T, method, url string, h map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	for k, v := range h {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultTransport.RoundTrip(req) // no automatic gzip handling
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// With Gzip, 103 Early Hints were kept as the status: the handler's 201 was
// dropped and the client got 200.
func TestGzipKeepsTheFinalStatusAfterEarlyHints(t *testing.T) {
	srv := gzipServer(t)
	resp := roundTrip(t, "POST", srv.URL+"/hints", map[string]string{"Accept-Encoding": "gzip"})
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("status %d, Content-Encoding %q; want 201, gzip", resp.StatusCode, resp.Header.Get("Content-Encoding"))
	}
}
