package aemeath_test

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// The owner of an IPv6 /48 has 65,536 /64s, and each was a client of its own:
// 327,680 tries at a login limited to 5.
func TestRateLimiterCountsAnIPv6Network(t *testing.T) {
	const limit = 5
	app := aemeath.New()
	app.Use(aemeath.RateLimiter(limit, time.Hour))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, "") })
	get := func(addr string) int {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code == 429 && w.Header().Get("Retry-After") == "" {
			t.Error("429 without Retry-After")
		}
		return w.Code
	}
	passed := 0
	for i := range 2000 {
		if get(fmt.Sprintf("[2001:db8:1:%x::1]:1", i)) == 200 {
			passed++
		}
	}
	if passed != limit*100 {
		t.Errorf("one /48 passed %d times, want %d", passed, limit*100)
	}
	// Another network, and IPv4, are not touched by it.
	for _, addr := range []string{"[2001:db8:2::1]:1", "203.0.113.7:1"} {
		if got := get(addr); got != 200 {
			t.Errorf("%s: %d", addr, got)
		}
	}
	// What one client is refused does not count against its neighbours.
	for range 10_000 {
		get("[2001:db8:3:1::1]:1")
	}
	if got := get("[2001:db8:3:2::1]:1"); got != 200 {
		t.Errorf("the neighbour of a client over its limit: %d", got)
	}
}
