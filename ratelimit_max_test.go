package aemeath_test

import (
	"math"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// The largest limit means no limit, for IPv6 as well.
func TestTheLargestRateLimit(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.RateLimiter(math.MaxInt, time.Minute))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
	for _, addr := range []string{"192.0.2.1:5", "[2001:db8::1]:5"} {
		for i := range 3 {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = addr
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Errorf("%s, request %d: %d", addr, i+1, w.Code)
			}
		}
	}
}
