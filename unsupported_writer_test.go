package aemeath_test

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
	"github.com/naufalraism/aemeath/session"
	"github.com/naufalraism/aemeath/tracing"
)

// A flush or a hijack that the connection does not support sends nothing, so
// the error after it is the answer. The client got an empty 200, with any one
// of these middlewares.
func TestErrorAfterAnUnsupportedFlushOrHijack(t *testing.T) {
	reg := metrics.New()
	tr := tracing.New(tracing.Config{ServiceName: "x"})
	for name, mw := range map[string]aemeath.Middleware{
		"nothing": func(next aemeath.HandlerFunc) aemeath.HandlerFunc { return next },
		"logger":  aemeath.Logger(),
		"gzip":    aemeath.Gzip(),
		"session": session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}),
		"metrics": reg.Middleware(),
		"tracing": tr.Middleware(),
	} {
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(mw)
		app.Handle("GET", "/flush", func(c *aemeath.Ctx) error {
			if name == "session" {
				session.From(c).Set("a", 1)
			}
			return http.NewResponseController(c.W).Flush()
		})
		app.Handle("GET", "/hijack", func(c *aemeath.Ctx) error {
			_, _, err := http.NewResponseController(c.W).Hijack()
			return err
		})
		app.Handle("GET", "/sse", func(c *aemeath.Ctx) error {
			_, err := c.SSE()
			return err
		})
		srv := httptest.NewServer(http.TimeoutHandler(app, time.Minute, "")) // supports none of them
		for _, path := range []string{"/flush", "/hijack", "/sse"} {
			res, err := http.Get(srv.URL + path)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if typ := res.Header.Get("Content-Type"); res.StatusCode != 500 || !strings.Contains(string(body), "internal server error") || !strings.HasPrefix(typ, "application/json") {
				t.Errorf("%s %s: %d %s %q, want a 500", name, path, res.StatusCode, typ, body)
			}
			if want := `route="` + path + `",status="500"} 1`; name == "metrics" && !strings.Contains(reg.Render(), want) {
				t.Errorf("metrics lack %s", want)
			}
		}
		srv.Close()
	}
}

// After a flush the answer is on its way, and after a hijack the connection is
// not the app's: an error that comes then must not be written into it.
func TestErrorAfterAFlushOrHijackIsNotWritten(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Handle("GET", "/flush", func(c *aemeath.Ctx) error {
		if err := http.NewResponseController(c.W).Flush(); err != nil {
			t.Error(err)
		}
		return errors.New("too late")
	})
	app.Handle("GET", "/hijack", func(c *aemeath.Ctx) error {
		conn, _, err := http.NewResponseController(c.W).Hijack()
		if err != nil {
			t.Error(err)
			return err
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n")
		_ = conn.Close()
		return errors.New("too late")
	})
	var log strings.Builder
	srv := httptest.NewUnstartedServer(app)
	srv.Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(&log, nil), slog.LevelError)
	srv.Start()
	for _, path := range []string{"/flush", "/hijack"} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || len(body) != 0 || err != nil {
			t.Errorf("%s: %d %q %v", path, res.StatusCode, body, err)
		}
	}
	srv.Close()
	if log.Len() != 0 {
		t.Errorf("the server complains: %s", log.String())
	}
}
