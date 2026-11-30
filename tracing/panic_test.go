package tracing_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/tracing"
)

// With Recover outside the tracing middleware, a panicking handler unwinds
// through it: its span must still be exported, as a failed 500.
func TestPanicSpanIsExported(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "svc", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.Use(aemeath.Recover())
	app.Use(tr.Middleware())
	app.Handle("GET", "/boom", func(c *aemeath.Ctx) error { panic("boom") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))
	if w.Code != 500 {
		t.Fatalf("status %d, want 500", w.Code)
	}
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	sp := col.spans()
	if len(sp) != 1 {
		t.Fatalf("want the panicking request's span, got %d spans", len(sp))
	}
	b, _ := json.Marshal(sp[0])
	if sp[0]["name"] != "GET /boom" || !strings.Contains(string(b), `"stringValue":"500"`) || !strings.Contains(string(b), `"status":{"code":2}`) {
		t.Errorf("want a failed GET /boom span with status 500, got %s", b)
	}
}

// A panic after the status went out still marks the span failed (the
// response was cut short), while a handler that returns without writing is
// a plain 200.
func TestPanicAfterWritingAndEmptySuccess(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "svc", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.Use(aemeath.Recover())
	app.Use(tr.Middleware())
	app.Handle("GET", "/half", func(c *aemeath.Ctx) error {
		_, _ = c.W.Write([]byte("partial"))
		panic("boom")
	})
	app.Handle("GET", "/empty", func(c *aemeath.Ctx) error { return nil })
	for _, p := range []string{"/half", "/empty"} {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range col.spans() {
		b, _ := json.Marshal(s)
		got[s["name"].(string)] = string(b)
	}
	if h := got["GET /half"]; !strings.Contains(h, `"stringValue":"200"`) || !strings.Contains(h, `"status":{"code":2}`) {
		t.Errorf("panic after writing: want status 200 and a failed span, got %s", h)
	}
	if e := got["GET /empty"]; !strings.Contains(e, `"stringValue":"200"`) || strings.Contains(e, `"status"`) {
		t.Errorf("empty success: want status 200 and no error, got %s", e)
	}
}
