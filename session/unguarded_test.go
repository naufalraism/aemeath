package session_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

type brokenStore struct{ session.Store }

func (brokenStore) Save(context.Context, string, map[string]any, time.Duration) error {
	return errors.New("the disk is full")
}

// When the session cannot be saved, what the handler wrote ("logged in") is
// replaced as a whole, and the log says why.
func TestAFailedSaveReplacesTheWholeAnswer(t *testing.T) {
	var logs bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	app.Use(session.Middleware(session.Config{Store: brokenStore{session.NewMemoryStore()}, Insecure: true}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		session.From(c).Set("user", 1)
		h := c.W.Header()
		h.Set("Content-Type", "text/html")
		h.Set("Content-Encoding", "br")
		h.Set("Content-Length", "9")
		_, err := c.W.Write([]byte("logged in"))
		return err
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	h := w.Header()
	if w.Code != 500 || strings.TrimSpace(w.Body.String()) != `{"error":"internal server error"}` ||
		h.Get("Content-Type") != "application/json" || h.Get("Content-Encoding") != "" || h.Get("Content-Length") != "" || h.Get("Set-Cookie") != "" {
		t.Errorf("%d %q %v", w.Code, w.Body, h)
	}
	if !strings.Contains(logs.String(), "the disk is full") {
		t.Errorf("logged: %s", logs.String())
	}
}

// The cookie goes with the headers, also when the handler starts with a
// Flush, as streams do.
func TestTheCookieIsSentWithAStream(t *testing.T) {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		s := session.From(c)
		s.Set("a", 1)
		s.Set("b", 1)
		s.Delete("b")
		if _, ok := s.Get("b"); ok {
			t.Error("a deleted key can still be read in the same request")
		}
		stream, err := c.SSE()
		if err != nil {
			return err
		}
		return stream.Send("", "x")
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if len(w.Result().Cookies()) != 1 || !w.Flushed {
		t.Errorf("cookies %v, flushed %v", w.Result().Cookies(), w.Flushed)
	}
}
