package aemeath_test

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// brokenPipe is a connection the client left: writes and flushes fail.
type brokenPipe struct {
	http.ResponseWriter
	after int // bytes that still go through
}

var errPipe = errors.New("broken pipe")

func (b *brokenPipe) Write(p []byte) (int, error) {
	if b.after -= len(p); b.after < 0 {
		return 0, errPipe
	}
	return b.ResponseWriter.Write(p)
}

func (b *brokenPipe) FlushError() error { return errPipe }

// A client that left is an error of the write, with Gzip too: a handler that
// streams stops then, instead of working for nobody.
func TestGzipTellsThatTheClientLeft(t *testing.T) {
	noise := make([]byte, 1<<20)
	x := uint32(1)
	for i := range noise { // does not compress
		x = x*1664525 + 1013904223
		noise[i] = byte(x >> 24)
	}
	for name, write := range map[string]func(w http.ResponseWriter) error{
		"a write": func(w http.ResponseWriter) error { _, err := w.Write(noise); return err },
		"a flush": func(w http.ResponseWriter) error { return http.NewResponseController(w).Flush() },
		"a flush2": func(w http.ResponseWriter) error {
			_, _ = w.Write(noise[:2000])
			return http.NewResponseController(w).Flush()
		},
	} {
		var got error
		app := aemeath.New()
		app.Use(aemeath.Gzip())
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { got = write(c.W); return nil })
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		app.ServeHTTP(&brokenPipe{ResponseWriter: httptest.NewRecorder(), after: 5}, r)
		if !errors.Is(got, errPipe) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Answers one after another, of every size around the limit, come out whole:
// compressors and buffers are used again.
func TestGzipAnswersComeOutWhole(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.Gzip(100))
	var body string
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		for s := body; s != ""; { // in pieces
			n := min(len(s), 37)
			if _, err := io.WriteString(c.W, s[:n]); err != nil {
				return err
			}
			s = s[n:]
		}
		return nil
	})
	app.Handle("HEAD", "/", func(c *aemeath.Ctx) error { c.W.Header().Set("Content-Length", "5"); return nil })
	for _, n := range []int{0, 1, 99, 100, 101, 5000, 0, 100, 70000, 3} {
		body = strings.Repeat("abc1", n/4+1)[:n]
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		got := w.Body.Bytes()
		packed := w.Header().Get("Content-Encoding") == "gzip"
		if packed != (n >= 100) {
			t.Errorf("%d bytes: compressed %v", n, packed)
		}
		if packed {
			zr, err := gzip.NewReader(bytes.NewReader(got))
			if err != nil {
				t.Fatal(err)
			}
			if got, err = io.ReadAll(zr); err != nil {
				t.Errorf("%d bytes: %v", n, err)
			}
		}
		if string(got) != body || w.Code != 200 {
			t.Errorf("%d bytes: %d, %d came out", n, w.Code, len(got))
		}
	}
	r := httptest.NewRequest("HEAD", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Header().Get("Content-Encoding") != "" || w.Header().Get("Content-Length") != "5" {
		t.Errorf("HEAD: %v", w.Header())
	}
}
