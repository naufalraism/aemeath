package metrics_test

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
)

// With Recover outside the metrics middleware, a panicking handler unwinds
// through it: the request must still be counted (as the 500 it becomes) and
// leave the in-flight gauge.
func TestPanicIsCountedAndLeavesInFlight(t *testing.T) {
	reg := metrics.New()
	app := aemeath.New()
	app.SetLogger(discard())
	app.Use(aemeath.Recover())
	app.Use(reg.Middleware())
	app.Handle("GET", "/boom", func(c *aemeath.Ctx) error { panic("boom") })
	for range 3 {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))
		if w.Code != 500 {
			t.Fatalf("status %d, want 500", w.Code)
		}
	}
	out := reg.Render()
	if !strings.Contains(out, "http_requests_in_flight 0\n") {
		t.Errorf("in-flight gauge did not come back to 0:\n%s", out)
	}
	if !strings.Contains(out, `http_requests_total{method="GET",route="/boom",status="500"} 3`) {
		t.Errorf("the three panics are not counted as 500:\n%s", out)
	}
	if !strings.Contains(out, `http_request_duration_seconds_count{method="GET",route="/boom"} 3`) {
		t.Errorf("the three panics have no duration:\n%s", out)
	}
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
