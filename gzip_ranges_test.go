package aemeath_test

import (
	"compress/gzip"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A compressed response must not invite range requests: a client resuming a
// compressed download with Range got the uncompressed bytes (Range responses
// are never compressed) glued to the compressed ones. Its ETag must not equal
// the uncompressed one either.
func TestGzipResponsesDoNotOfferRanges(t *testing.T) {
	srv := gzipServer(t)
	resp := roundTrip(t, "GET", srv.URL+"/s/big.txt", map[string]string{"Accept-Encoding": "gzip"})
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("not compressed")
	}
	if ar := resp.Header.Get("Accept-Ranges"); ar != "" {
		t.Errorf("a compressed response says Accept-Ranges: %s", ar)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(zr); len(b) != 6000 {
		t.Errorf("decompressed %d bytes, want 6000", len(b))
	}
	plain := roundTrip(t, "GET", srv.URL+"/s/big.txt", map[string]string{"Accept-Encoding": "identity"})
	if plain.Header.Get("Accept-Ranges") != "bytes" {
		t.Error("an uncompressed response lost Accept-Ranges")
	}
}

// A strong ETag set by the handler names the uncompressed bytes; on a
// compressed response it is made weak, as the bytes differ.
func TestGzipWeakensAStrongETag(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.Gzip())
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error {
		c.W.Header().Set("ETag", `"v1"`)
		return c.Text(200, strings.Repeat("z", 3000))
	})
	app.Handle("GET", "/w", func(c *aemeath.Ctx) error {
		c.W.Header().Set("ETag", `W/"v1"`)
		return c.Text(200, strings.Repeat("z", 3000))
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	app.ServeHTTP(rec, req)
	if got := rec.Header().Get("ETag"); got != `W/"v1"` {
		t.Errorf("ETag %q, want W/\"v1\"", got)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/w", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	app.ServeHTTP(rec, req)
	if got := rec.Header().Get("ETag"); got != `W/"v1"` {
		t.Errorf("weak ETag became %q", got)
	}
}
