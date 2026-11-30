package aemeath

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A flood of distinct addresses used to grow the visitor map without bound
// (300,000 clients: +28 MB, and a 55 ms stall while the sweep held the lock).
// The map now stops at MaxClients; new clients past it share one bucket.
func TestRateLimiterCapsTrackedClients(t *testing.T) {
	rl := newRateLimiter(2, time.Minute, []RateLimitOption{RateLimitMaxClients(100)})
	now := time.Now()
	for i := range 100 {
		rl.allow(fmt.Sprintf("10.0.%d.%d", i>>8, i&255), now)
	}
	// A client tracked before the map filled keeps its own limit.
	if ok, _ := rl.allow("10.0.0.0", now); !ok {
		t.Fatal("a tracked client lost its own allowance")
	}
	if ok, _ := rl.allow("10.0.0.0", now); ok {
		t.Fatal("a tracked client went past its own limit")
	}
	// The overflow bucket allows limit × 100 requests in all, then refuses.
	var allowed int
	for i := range 1000 {
		if ok, _ := rl.allow(fmt.Sprintf("192.168.%d.%d", i>>8, i&255), now); ok {
			allowed++
		}
	}
	if allowed != 200 {
		t.Fatalf("overflow bucket allowed %d of 1000 new clients, want 200 (limit 2 × 100)", allowed)
	}
	if n := len(rl.visitors); n != 100 {
		t.Fatalf("%d clients tracked, want the cap of 100", n)
	}
	// Once the window passes, expired clients are swept and there is room.
	later := now.Add(time.Minute)
	if ok, _ := rl.allow("172.16.0.1", later); !ok {
		t.Fatal("a new client after the window was refused")
	}
	if _, tracked := rl.visitors["172.16.0.1"]; !tracked {
		t.Fatal("a new client after the window was not tracked on its own")
	}
}

func TestRateLimiterDefaultCapAndWarning(t *testing.T) {
	if rl := newRateLimiter(1, time.Minute, nil); rl.maxClients != DefaultRateLimitMaxClients {
		t.Fatalf("default cap %d, want %d", rl.maxClients, DefaultRateLimitMaxClients)
	}
	var logs bytes.Buffer
	a := New()
	a.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	a.Use(RateLimiter(5, time.Minute, RateLimitMaxClients(3)))
	a.Handle("GET", "/", func(c *Ctx) error { return c.Text(200, "ok") })
	for i := range 10 {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = fmt.Sprintf("10.1.1.%d:1", i)
		a.ServeHTTP(httptest.NewRecorder(), r)
	}
	if n := strings.Count(logs.String(), "RateLimiter is tracking"); n != 1 {
		t.Fatalf("warning logged %d times, want once:\n%s", n, logs.String())
	}
}

func TestRateLimitMaxClientsMustBePositive(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("RateLimitMaxClients(0) did not panic")
		}
	}()
	RateLimitMaxClients(0)
}
