package metrics_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/upgradetest"
	"github.com/naufalraism/aemeath/metrics"
)

// After 103 Early Hints the final status is the one to count.
func TestEarlyHintsCountTheFinalStatus(t *testing.T) {
	reg := metrics.New()
	app := aemeath.New()
	app.Use(reg.Middleware())
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error {
		c.W.WriteHeader(http.StatusEarlyHints)
		c.W.WriteHeader(http.StatusCreated)
		return nil
	})
	srv := httptest.NewServer(app) // a real server: the recorder keeps the first status
	defer srv.Close()
	res, err := http.Get(srv.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status %d, want 201", res.StatusCode)
	}
	out := reg.Render()
	if !strings.Contains(out, `http_requests_total{method="GET",route="/x",status="201"} 1`) || strings.Contains(out, `status="103"`) {
		t.Errorf("want the request counted as 201, got:\n%s", out)
	}
}

// 101 Switching Protocols is final: an upgraded request counts as 101.
func TestUpgradeCountsAs101(t *testing.T) {
	reg := metrics.New()
	app := aemeath.New()
	app.Use(reg.Middleware())
	app.Handle("GET", "/ws", upgradetest.Handler)
	srv := httptest.NewServer(app)
	defer srv.Close()
	res, err := upgradetest.Do(srv.URL + "/ws")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status %d, want 101", res.StatusCode)
	}
	// The middleware records once the handler has returned, a moment after
	// the 101 reached the client.
	var out string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if out = reg.Render(); strings.Contains(out, `route="/ws",status=`) {
			break
		}
	}
	if !strings.Contains(out, `route="/ws",status="101"} 1`) {
		t.Errorf("want the upgrade counted as 101, got:\n%s", out)
	}
}
