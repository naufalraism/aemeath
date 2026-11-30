package tracing_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/upgradetest"
	"github.com/naufalraism/aemeath/tracing"
)

// After 103 Early Hints the span records the final status.
func TestEarlyHintsRecordTheFinalStatus(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "svc", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.Use(tr.Middleware())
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
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(col.spans())
	if res.StatusCode != http.StatusCreated || !strings.Contains(string(b), `"http.response.status_code","value":{"stringValue":"201"}`) {
		t.Errorf("client got %d; spans: %s; want 201 in both", res.StatusCode, b)
	}
}

// 101 Switching Protocols is final: an upgraded request records 101.
func TestUpgradeRecords101(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "svc", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.Use(tr.Middleware())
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
	// The span ends once the handler has returned, a moment after the 101
	// reached the client.
	var b []byte
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if err := tr.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		if b, _ = json.Marshal(col.spans()); strings.Contains(string(b), "status_code") {
			break
		}
	}
	if !strings.Contains(string(b), `"http.response.status_code","value":{"stringValue":"101"}`) {
		t.Errorf("want the upgrade recorded as 101, spans: %s", b)
	}
}
