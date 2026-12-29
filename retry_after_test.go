package aemeath_test

import (
	"math"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// Retry-After is a whole number of seconds that is never too early, and never
// negative, whatever the window.
func TestRetryAfterForEveryWindow(t *testing.T) {
	for window, want := range map[time.Duration][2]int64{
		time.Minute: {59, 60}, time.Second: {1, 1}, 1500 * time.Millisecond: {1, 2}, 300 * time.Millisecond: {1, 1},
		math.MaxInt64: {math.MaxInt64/1_000_000_000 - 1, math.MaxInt64/1_000_000_000 + 1},
	} {
		app := aemeath.New()
		app.Use(aemeath.RateLimiter(1, window))
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
		w := httptest.NewRecorder()
		for range 2 {
			w = httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		}
		n, err := strconv.ParseInt(w.Header().Get("Retry-After"), 10, 64)
		if w.Code != 429 || err != nil || n < want[0] || n > want[1] {
			t.Errorf("%v: %d, Retry-After %q", window, w.Code, w.Header().Get("Retry-After"))
		}
	}
}
