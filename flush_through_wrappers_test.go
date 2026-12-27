package aemeath_test

import (
	"bufio"
	"io"
	"log/slog"
	"net"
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

// ownWriter is what a middleware of an app may put around the response: it has
// Unwrap, as net/http asks, and no Flush.
type ownWriter struct{ http.ResponseWriter }

func (w ownWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// An event must reach the client at once, whatever is around the response.
// With an own wrapper below Logger, Gzip, a session, metrics or tracing, the
// events stayed in the buffer of the server, and Send returned no error.
func TestEventsPassWrappersWithoutFlush(t *testing.T) {
	own := func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error { c.W = ownWriter{c.W}; return next(c) }
	}
	tracer := tracing.New(tracing.Config{ServiceName: "x"})
	for name, mw := range map[string]aemeath.Middleware{
		"Logger":  aemeath.SlogLogger(slog.New(slog.DiscardHandler)),
		"Gzip":    aemeath.Gzip(),
		"session": session.Middleware(session.Config{Store: session.NewMemoryStore()}),
		"metrics": metrics.New().Middleware(),
		"tracing": tracer.Middleware(),
	} {
		t.Run(name, func(t *testing.T) {
			app := aemeath.New()
			app.Use(own, mw)
			app.Handle("GET", "/", func(c *aemeath.Ctx) error {
				s, err := c.SSE()
				if err != nil {
					return err
				}
				if err := s.Send("", "hello"); err != nil {
					return err
				}
				<-c.Context().Done()
				return nil
			})
			srv := httptest.NewServer(app)
			defer srv.Close()
			conn, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\nAccept-Encoding: gzip\r\n\r\n")
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			for r := bufio.NewReader(conn); ; {
				line, err := r.ReadString('\n')
				if err != nil {
					t.Fatalf("the event did not arrive: %v", err)
				}
				if strings.Contains(line, "hello") {
					return
				}
			}
		})
	}
}

// Send says that an event did not arrive, for the event itself and not only
// for the next one.
func TestSendReportsAStreamNobodyReads(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.SlogLogger(slog.New(slog.DiscardHandler)))
	const limit = 300 * time.Millisecond
	type result struct {
		took time.Duration
		err  error
	}
	slow := make(chan result, 1)
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		s, err := c.SSE()
		if err != nil {
			return err
		}
		s.SetWriteTimeout(limit)
		for {
			start := time.Now()
			err := s.Send("", strings.Repeat("x", 3000)) // less than the server's buffer: only the flush can fail
			if took := time.Since(start); took >= limit || err != nil {
				slow <- result{took, err}
				return nil
			}
		}
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	select {
	case r := <-slow:
		if r.err == nil {
			t.Errorf("Send took %v and said that the event was sent", r.took)
		}
	case <-time.After(20 * time.Second):
		t.Error("Send never ended")
	}
}
