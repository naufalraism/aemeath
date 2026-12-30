package tracing_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/tracing"
)

// Things the package does that no test looked at.

// What a span says about each way a request can end.
func TestTheStatusOfASpan(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "s", Endpoint: col.srv.URL})
	defer func() { _ = tr.Shutdown(context.Background()) }()
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(aemeath.Recover(), tr.Middleware())
	paths := map[string]func(c *aemeath.Ctx) error{
		"/ok":           func(c *aemeath.Ctx) error { return c.Text(201, "x") },
		"/written":      func(c *aemeath.Ctx) error { _, err := io.WriteString(c.W, "x"); return err },
		"/twice":        func(c *aemeath.Ctx) error { c.W.WriteHeader(202); c.W.WriteHeader(500); return nil },
		"/404":          func(c *aemeath.Ctx) error { return aemeath.NotFound("x") },
		"/500":          func(c *aemeath.Ctx) error { return errors.New("x") },
		"/late":         func(c *aemeath.Ctx) error { _ = c.Text(200, "x"); return errors.New("late") },
		"/panic":        func(c *aemeath.Ctx) error { panic("x") },
		"/panic/late":   func(c *aemeath.Ctx) error { _ = c.Text(200, "x"); panic("x") },
		"/panic/plain":  func(c *aemeath.Ctx) error { _, _ = io.WriteString(c.W, "x"); panic("x") },
		"/hint":         func(c *aemeath.Ctx) error { c.W.WriteHeader(103); return aemeath.Conflict("x") },
		"/nothing/sent": func(c *aemeath.Ctx) error { return nil },
	}
	want := map[string]string{"/ok": "201 fine", "/written": "200 fine", "/twice": "202 fine", "/404": "404 fine", "/500": "500 failed", "/late": "200 fine",
		"/panic": "500 failed", "/panic/late": "200 failed", "/panic/plain": "200 failed", "/hint": "409 fine", "/nothing/sent": "200 fine"}
	for p, h := range paths {
		app.Handle("GET", p, h)
		get(app, p, nil)
	}
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, s := range col.spans() {
		path := attr(s, "url.path")
		how := "fine"
		if st, _ := s["status"].(map[string]any); st["code"] == float64(2) {
			how = "failed"
		}
		if got := attr(s, "http.response.status_code") + " " + how; got != want[path] {
			t.Errorf("%s: %s, want %s", path, got, want[path])
		}
		var from, to int64
		_, _ = fmt.Sscan(s["startTimeUnixNano"].(string), &from)
		_, _ = fmt.Sscan(s["endTimeUnixNano"].(string), &to)
		if from <= 0 || to < from || to > time.Now().UnixNano() {
			t.Errorf("%s: from %d to %d", path, from, to)
		}
		seen++
	}
	if seen != len(paths) {
		t.Errorf("%d spans for %d requests", seen, len(paths))
	}
}

// How many traces are kept, and who decides.
func TestSampling(t *testing.T) {
	const n = 400
	for _, c := range []struct {
		name   string
		cfg    tracing.Config
		parent string // the flags of an incoming traceparent, "" for none
		lo, hi int
	}{
		{"all", tracing.Config{SampleRatio: 1}, "", n, n},
		{"none given means all", tracing.Config{}, "", n, n},
		{"too large means all", tracing.Config{SampleRatio: 2}, "", n, n},
		{"half", tracing.Config{SampleRatio: .5}, "", n / 4, 3 * n / 4},
		{"the caller wants it", tracing.Config{SampleRatio: 1e-9}, "01", n, n},
		{"the caller does not", tracing.Config{SampleRatio: 1}, "00", 0, 0},
		{"the caller is not asked, all", tracing.Config{SampleRatio: 1, IgnoreIncomingSampling: true}, "00", n, n},
		{"the caller is not asked, none", tracing.Config{SampleRatio: 1e-9, IgnoreIncomingSampling: true}, "01", 0, 1},
		{"the caller is not asked, half", tracing.Config{SampleRatio: .5, IgnoreIncomingSampling: true}, "01", n / 4, 3 * n / 4},
		{"no caller, half", tracing.Config{SampleRatio: .5, IgnoreIncomingSampling: true}, "", n / 4, 3 * n / 4},
	} {
		col := newCollector(t, 200)
		c.cfg.ServiceName, c.cfg.Endpoint, c.cfg.QueueSize = "s", col.srv.URL, 2*n
		tr := tracing.New(c.cfg)
		app := aemeath.New()
		app.Use(tr.Middleware())
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return nil })
		h := map[string]string{}
		if c.parent != "" {
			h["traceparent"] = "00-" + parentTrace + "-00f067aa0ba902b7-" + c.parent
		}
		for range n {
			get(app, "/", h)
		}
		if err := tr.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := len(col.spans()); got < c.lo || got > c.hi {
			t.Errorf("%s: %d of %d requests, want %d to %d", c.name, got, n, c.lo, c.hi)
		}
	}
}

// A broken traceparent starts a new trace: nothing of it is used.
func TestABrokenTraceparentIsNotUsed(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "s", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.Use(tr.Middleware())
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return nil })
	for _, h := range []string{"00", "00-" + parentTrace, "00-" + parentTrace + "-00f067aa0ba902b7", "00-" + parentTrace + "-00f067aa0ba902b7-01-x", "ff-" + parentTrace + "-00f067aa0ba902b7-01", "00-" + parentTrace + "-0000000000000000-01"} {
		get(app, "/", map[string]string{"traceparent": h})
	}
	if err := tr.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := col.spans()
	if len(got) != 6 {
		t.Fatalf("%d spans", len(got))
	}
	for _, s := range got {
		if s["traceId"] == parentTrace || s["parentSpanId"] != nil {
			t.Errorf("%v %v", s["traceId"], s["parentSpanId"])
		}
	}
	// After Shutdown a span costs nothing, and ending one twice sends it once.
	_, late := tr.Start(context.Background(), "late")
	late.End()
	if err := tr.Flush(context.Background()); err != nil {
		t.Error(err)
	}
	if err := tr.Shutdown(context.Background()); err != nil {
		t.Error("a second Shutdown:", err)
	}
}

// Without Flush and below BatchSize, spans leave when FlushInterval is over;
// a full batch does not wait for that. One that ends twice is sent once.
func TestSpansLeaveByThemselves(t *testing.T) {
	for name, cfg := range map[string]tracing.Config{
		"interval": {FlushInterval: 30 * time.Millisecond, BatchSize: 100},
		"batch":    {FlushInterval: time.Hour, BatchSize: 3},
	} {
		col := newCollector(t, 200)
		cfg.ServiceName, cfg.Endpoint = "s", col.srv.URL
		tr := tracing.New(cfg)
		for range 3 {
			_, s := tr.Start(context.Background(), "x")
			s.End()
			s.End()
		}
		for end := time.Now().Add(5 * time.Second); len(col.spans()) < 3 && time.Now().Before(end); {
			time.Sleep(5 * time.Millisecond)
		}
		if n := len(col.spans()); n != 3 {
			t.Errorf("%s: %d spans, want 3", name, n)
		}
		if err := tr.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		if n := len(col.spans()); n != 3 {
			t.Errorf("%s: %d spans after Shutdown, want 3", name, n)
		}
	}
}
