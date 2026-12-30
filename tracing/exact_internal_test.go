package tracing

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// collector counts the exports it gets, and what became of its answers.
type collector struct{ got, read, closed atomic.Int32 }

type answer struct {
	io.Reader
	c *collector
}

func (a answer) Read(p []byte) (int, error) { a.c.read.Add(1); return a.Reader.Read(p) }
func (a answer) Close() error               { a.c.closed.Add(1); return nil }

func (c *collector) RoundTrip(*http.Request) (*http.Response, error) {
	c.got.Add(1)
	return &http.Response{StatusCode: 200, Body: answer{strings.NewReader("ok"), c}}, nil
}

func collected(cfg Config) (*Tracer, *collector) {
	c := &collector{}
	cfg.ServiceName, cfg.Endpoint, cfg.HTTPClient = "s", "http://collector", &http.Client{Transport: c}
	return New(cfg), c
}

func TestNothingIsSentForNothing(t *testing.T) {
	tr, c := collected(Config{FlushInterval: time.Millisecond})
	_, s := tr.Start(t.Context(), "a")
	s.End()
	if err := tr.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	_ = tr.Flush(t.Context())
	for range 3 {
		if err := tr.Shutdown(t.Context()); err != nil {
			t.Error(err)
		}
	}
	if c.got.Load() != 1 || c.read.Load() == 0 || c.closed.Load() != 1 {
		t.Errorf("%d exports, %d reads and %d closes of the answer", c.got.Load(), c.read.Load(), c.closed.Load())
	}

	// After Shutdown nothing starts again.
	tr, c = collected(Config{})
	_ = tr.Shutdown(t.Context())
	_, s = tr.Start(t.Context(), "late")
	s.End()
	if tr.started || len(tr.queue) != 0 || c.got.Load() != 0 {
		t.Errorf("started %v, %d waiting, %d sent", tr.started, len(tr.queue), c.got.Load())
	}
}

func TestTheLoggerOfTheConfigStays(t *testing.T) {
	var mine, apps bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&apps, nil)))
	for _, own := range []bool{true, false} {
		cfg := Config{ServiceName: "s"}
		if own {
			cfg.Logger = slog.New(slog.NewTextHandler(&mine, nil))
		}
		tr := New(cfg)
		if err := tr.Apply(app); err != nil {
			t.Fatal(err)
		}
		tr.log().Info("x")
		if (mine.Len() > 0) != own || (apps.Len() > 0) == own {
			t.Errorf("own %v: mine %q, the app's %q", own, mine.String(), apps.String())
		}
		mine.Reset()
		apps.Reset()
	}
	if New(Config{ServiceName: "s"}).log() != slog.Default() {
		t.Error("no logger")
	}
}

func TestLongTextsAreCut(t *testing.T) {
	for in, want := range map[string]int{
		strings.Repeat("a", maxClientAttr):                maxClientAttr,
		strings.Repeat("a", maxClientAttr+1):              maxClientAttr + 3,
		strings.Repeat("a", maxClientAttr-1) + "\u00e9xx": maxClientAttr + 2,
		strings.Repeat("\x80", 2*maxClientAttr):           3, // no letter begins anywhere
	} {
		if got := len(clip(in)); got != want {
			t.Errorf("%d bytes: %d, want %d", len(in), got, want)
		}
	}
}

type deadWriter struct{ *httptest.ResponseRecorder }

func (deadWriter) FlushError() error { return io.ErrClosedPipe }

func TestTheStatusOfASpan(t *testing.T) {
	tr := New(Config{ServiceName: "s"})
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(aemeath.Recover(), tr.Middleware())
	var span *Span
	refuse := aemeath.NewError(418, "teapot")
	for path, c := range map[string]struct {
		h    aemeath.HandlerFunc
		want string
	}{
		"/ok-then-error": {func(c *aemeath.Ctx) error { c.W.WriteHeader(200); return refuse }, "200"},
		"/error":         {func(*aemeath.Ctx) error { return refuse }, "418"},
		"/hints":         {func(c *aemeath.Ctx) error { c.W.WriteHeader(103); return refuse }, "418"},
		"/last":          {func(c *aemeath.Ctx) error { c.W.WriteHeader(999); return nil }, "999"},
		"/beyond":        {func(c *aemeath.Ctx) error { c.W.WriteHeader(1000); return nil }, "500"},
		"/switch":        {func(c *aemeath.Ctx) error { c.W.WriteHeader(101); return refuse }, "101"},
		"/gone": {func(c *aemeath.Ctx) error {
			if err := http.NewResponseController(c.W).Flush(); !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("a flush that failed: %v", err)
			}
			return refuse
		}, "200"},
	} {
		app.Handle("GET", path, func(ctx *aemeath.Ctx) error { span = FromContext(ctx.Context()); return c.h(ctx) })
		app.ServeHTTP(deadWriter{httptest.NewRecorder()}, httptest.NewRequest("GET", path, nil))
		if got := span.attrs["http.response.status_code"]; got != c.want || span.attrs["http.route"] != path {
			t.Errorf("%s: %s, want %s (%v)", path, got, c.want, span.attrs)
		}
	}
}

// In a ServeMux around the app, a path without a route has the pattern of
// that mux.
func TestASpanUnderAnotherMux(t *testing.T) {
	tr := New(Config{ServiceName: "x", Endpoint: "http://127.0.0.1:1", SampleRatio: 1})
	app := aemeath.New()
	var span *Span
	app.Use(tr.Middleware(), func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error { span = FromContext(c.Context()); return next(c) }
	})
	mux := http.NewServeMux()
	mux.Handle("/api/", app)
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/none", nil))
	span.mu.Lock()
	defer span.mu.Unlock()
	if span.name != "GET /api/" {
		t.Errorf("%q", span.name)
	}
}
