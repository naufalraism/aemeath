package session_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// When the session of a stream cannot be saved, the client gets the 500 at
// once and the handler an error. It went on sending into nothing, and the
// client waited, without an answer, for as long as the stream was meant to run.
func TestAStreamEndsWhenItsSessionCannotBeSaved(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(session.Middleware(session.Config{Store: failingStore{}}))
	left := make(chan error, 1)
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		session.From(c).Set("seen", true)
		s, err := c.SSE()
		for err == nil && c.Context().Err() == nil {
			err = s.Send("", "tick")
			time.Sleep(10 * time.Millisecond)
		}
		left <- err
		return err
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("no answer: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if res.StatusCode != 500 || err != nil || string(body) != "{\"error\":\"internal server error\"}\n" {
		t.Errorf("%d %q %v", res.StatusCode, body, err)
	}
	if err := <-left; err == nil {
		t.Error("the handler was not told")
	}
}

// The client gets the 500 at once, also when the handler goes on.
func TestTheErrorOfAFailedStreamDoesNotWaitForTheHandler(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(session.Middleware(session.Config{Store: failingStore{}}))
	answered := make(chan struct{})
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		session.From(c).Set("seen", true)
		_ = http.NewResponseController(c.W).Flush()
		select {
		case <-answered:
		case <-time.After(3 * time.Second):
			t.Error("the answer waits for the handler")
		}
		return nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	close(answered)
	_ = res.Body.Close()
	if res.StatusCode != 500 {
		t.Error(res.StatusCode)
	}
}
