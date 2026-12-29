package aemeath_test

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
	"github.com/naufalraism/aemeath/session"
	"github.com/naufalraism/aemeath/tracing"
)

// Code from before ResponseController asks the writer itself: w.(http.Flusher).
func TestEveryWriterIsAFlusher(t *testing.T) {
	none := func(next aemeath.HandlerFunc) aemeath.HandlerFunc { return next }
	for name, mw := range map[string]aemeath.Middleware{
		"none": none, "Logger": aemeath.Logger(), "Gzip": aemeath.Gzip(1), "metrics": metrics.New().Middleware(),
		"tracing": tracing.New(tracing.Config{ServiceName: "x"}).Middleware(), "session": session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}),
	} {
		app := aemeath.New()
		app.Use(mw)
		read := make(chan bool)
		app.Handle("GET", "/", func(c *aemeath.Ctx) error {
			f, ok := c.W.(http.Flusher)
			if !ok {
				t.Errorf("%s: no http.Flusher", name)
				return nil
			}
			_, _ = io.WriteString(c.W, "one\n")
			f.Flush()
			select {
			case <-read:
			case <-time.After(5 * time.Second):
				t.Errorf("%s: the client got nothing", name)
			}
			_, err := io.WriteString(c.W, "two\n")
			return err
		})
		srv := httptest.NewServer(app)
		res, err := http.Get(srv.URL) // unpacks gzip
		if err != nil {
			t.Fatal(err)
		}
		in := bufio.NewReader(res.Body)
		if line, err := in.ReadString('\n'); line != "one\n" {
			t.Errorf("%s: %q %v", name, line, err)
		}
		close(read)
		if line, err := in.ReadString('\n'); line != "two\n" {
			t.Errorf("%s: %q %v", name, line, err)
		}
		_ = res.Body.Close()
		srv.Close()
	}
}
