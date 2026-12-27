package metrics_test

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
)

// A counter without labels is there from the start, with 0 (an alert on its
// rate needs that); a stream is passed on; the status is the one that was sent; and Prometheus sees its format.
func TestWhatPrometheusReads(t *testing.T) {
	reg := metrics.New()
	reg.Counter("orders_total", "h")
	reg.Counter("by_kind_total", "h", "kind")
	app := aemeath.New()
	app.Use(reg.Middleware())
	app.Handle("GET", "/metrics", reg.Handler())
	app.Handle("GET", "/events", func(c *aemeath.Ctx) error {
		s, err := c.SSE()
		if err != nil {
			return err
		}
		return s.Send("", 1)
	})
	app.Handle("GET", "/late", func(c *aemeath.Ctx) error {
		_, _ = c.W.Write([]byte("sent"))
		return errors.New("too late for a 500")
	})
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/late", nil))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/events", nil))
	if !w.Flushed {
		t.Error("the stream was held back")
	}
	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if ct := w.Header().Get("Content-Type"); ct != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if out := w.Body.String(); !strings.Contains(out, "\norders_total 0\n") || !strings.Contains(out, `route="/late",status="200"} 1`) || strings.Contains(out, "\nby_kind_total") {
		t.Errorf("got\n%s", out)
	}
}
