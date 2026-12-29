package metrics_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
)

// A call with the wrong number of label values panics. It kept the lock of
// the metric: one such request, and every later one that used the metric, and
// /metrics, waited for good.
func TestAPanicLeavesTheMetricUsable(t *testing.T) {
	reg := metrics.New()
	c, g, h := reg.Counter("c", "h", "a"), reg.Gauge("g", "h", "a"), reg.Histogram("h", "h", nil, "a")
	app := aemeath.New()
	app.Use(aemeath.Recover())
	app.Handle("GET", "/metrics", reg.Handler())
	bad := map[string]func(){"Inc": func() { c.Inc() }, "Set": func() { g.Set(1) }, "Add": func() { g.Add(1) }, "Observe": func() { h.Observe(1) }}
	app.Handle("GET", "/bad/{how}", func(c *aemeath.Ctx) error { bad[c.R.PathValue("how")](); return nil })
	app.Handle("GET", "/good", func(ctx *aemeath.Ctx) error {
		c.Inc("x")
		g.Set(1, "x")
		h.Observe(1, "x")
		return ctx.Text(200, "ok")
	})
	for how := range bad {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/bad/"+how, nil))
		if w.Code != 500 {
			t.Errorf("%s: %d", how, w.Code)
		}
		for _, path := range []string{"/good", "/metrics"} {
			done := make(chan int, 1)
			go func() {
				w := httptest.NewRecorder()
				app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
				done <- w.Code
			}()
			select {
			case code := <-done:
				if code != 200 {
					t.Errorf("%s after %s: %d", path, how, code)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("%s hangs after a panic in %s", path, how)
			}
		}
	}
}
