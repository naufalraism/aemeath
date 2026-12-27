package tracing_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/tracing"
)

// What a collector needs: the route, JSON, spans as soon as a batch is full,
// and the rest when the app stops.
func TestSpansReachTheCollector(t *testing.T) {
	c := newCollector(t, 200)
	kind := make(chan string, 10)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind <- r.Header.Get("Content-Type")
		c.srv.Config.Handler.ServeHTTP(w, r)
	}))
	defer front.Close()
	tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: front.URL, BatchSize: 2, FlushInterval: time.Hour})
	app := aemeath.New()
	app.Use(tr.Middleware())
	if err := app.RegisterPlugin(tr); err != nil {
		t.Fatal(err)
	}
	if got, ok := aemeath.Lookup[*tracing.Tracer](app); !ok || got != tr {
		t.Error("the plugin does not provide the tracer")
	}
	app.Handle("GET", "/users/{id}", func(c *aemeath.Ctx) error {
		if p := tracing.FromContext(c.Context()).Traceparent(); !strings.HasSuffix(p, "-01") {
			t.Errorf("a span that is recorded is passed on as %q", p)
		}
		return nil
	})
	srv := app.NewServer("127.0.0.1:0")
	for range 3 {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/users/7", nil))
	}
	for end := time.Now().Add(5 * time.Second); len(c.spans()) < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("a full batch was not sent: %d spans", len(c.spans()))
		}
	}
	go func() { time.Sleep(50 * time.Millisecond); _ = srv.Close() }()
	if err := app.Serve(srv); err != nil {
		t.Fatal(err)
	}
	spans := c.spans()
	if len(spans) != 3 {
		t.Fatalf("%d spans after the app stopped, want 3", len(spans))
	}
	if route := attr(spans[0], "http.route"); route != "/users/{id}" {
		t.Errorf("http.route = %q", route)
	}
	if ct := <-kind; ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}
}

func attr(span map[string]any, key string) string {
	for _, a := range span["attributes"].([]any) {
		if m := a.(map[string]any); m["key"] == key {
			s, _ := m["value"].(map[string]any)["stringValue"].(string)
			return s
		}
	}
	return ""
}

// Spans that could not be sent are counted.
func TestSpansThatWereNotSentAreCounted(t *testing.T) {
	for name, url := range map[string]string{"refused": newCollector(t, 500).srv.URL, "unreachable": "http://127.0.0.1:1", "bad address": "http://[::1"} {
		tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: url, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		_, span := tr.Start(t.Context(), "a")
		span.End()
		_ = tr.Shutdown(t.Context())
		if tr.Dropped() != 1 {
			t.Errorf("%s: Dropped() = %d, want 1", name, tr.Dropped())
		}
	}
}
