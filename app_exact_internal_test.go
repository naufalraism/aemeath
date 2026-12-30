package aemeath

import (
	"bytes"
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"
)

// loggedApp is an app that logs to the returned buffer.
func loggedApp() (*App, *bytes.Buffer) {
	var log bytes.Buffer
	app := New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	return app, &log
}

// stopAtOnce sends the stop signal to every server that starts.
func stopAtOnce(t *testing.T) {
	old := notifySignals
	t.Cleanup(func() { notifySignals = old })
	notifySignals = func(ch chan<- os.Signal, _ ...os.Signal) {
		go func() { time.Sleep(20 * time.Millisecond); ch <- os.Interrupt }()
	}
}

func TestWhatTheLogsSayOfAStop(t *testing.T) {
	stopAtOnce(t)
	app, log := loggedApp()
	var hook context.Context
	app.OnShutdown(func(ctx context.Context) error {
		hook = ctx
		app.OnShutdown(func(context.Context) error { return nil }) // not a deadlock
		return ctx.Err()
	})
	if err := app.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	want := []string{"server listening", "shutting down gracefully", "server stopped gracefully"}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != len(want) {
		t.Fatalf("%s", log)
	}
	for i, w := range want {
		if !strings.Contains(lines[i], w) {
			t.Errorf("line %d: %s, want %s", i, lines[i], w)
		}
	}
	if hook.Err() == nil {
		t.Error("the context of a hook that is done goes on")
	}

	app, log = loggedApp()
	app.SetShutdownDelay(time.Millisecond)
	if err := app.Listen("127.0.0.1:0"); err != nil || !strings.Contains(log.String(), "stop signal received") {
		t.Errorf("a delay: %v %s", err, log)
	}

	// A request that does not end in time is cut off, and the log says so.
	app, log = loggedApp()
	app.SetShutdownTimeout(10 * time.Millisecond)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := app.NewServer("")
	entered, cutOff := make(chan struct{}), make(chan struct{})
	app.Handle("GET", "/", func(c *Ctx) error { close(entered); <-c.R.Context().Done(); close(cutOff); return nil })
	notifySignals = func(ch chan<- os.Signal, _ ...os.Signal) { go func() { <-entered; ch <- os.Interrupt }() }
	go func() {
		if res, err := http.Get("http://" + ln.Addr().String()); err == nil {
			_ = res.Body.Close()
		}
	}()
	srv.Handler = app
	if err := app.run(srv, func() error { return srv.Serve(ln) }); err != nil {
		t.Error(err)
	}
	select {
	case <-cutOff:
	case <-time.After(10 * time.Second):
		t.Error("the request goes on after the server was closed")
	}
	for _, w := range []string{"graceful shutdown failed", "closed forcefully"} {
		if !strings.Contains(log.String(), w) {
			t.Errorf("no %q in %s", w, log)
		}
	}

	app, log = loggedApp()
	t.Setenv(EnvTypeScriptOut, t.TempDir())
	if err := app.Listen("127.0.0.1:0"); err != nil || !strings.Contains(log.String(), "exited without starting the server") {
		t.Errorf("only the files: %v %s", err, log)
	}
}

// After Listen the program has its signals back.
func TestTheSignalsAreGivenBack(t *testing.T) {
	old := notifySignals
	t.Cleanup(func() { notifySignals = old })
	var held chan<- os.Signal
	notifySignals = func(ch chan<- os.Signal, sig ...os.Signal) {
		held = ch
		old(ch, sig...)
		go func() { ch <- os.Interrupt }()
	}
	app, _ := loggedApp()
	if err := app.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	mine := make(chan os.Signal, 1)
	old(mine, os.Interrupt)
	defer signal.Stop(mine)
	me, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := me.Signal(os.Interrupt); err != nil {
		t.Skipf("no signals to oneself here: %v", err)
	}
	<-mine
	time.Sleep(20 * time.Millisecond)
	if len(held) != 0 {
		t.Error("a server that has stopped still takes the signals")
	}
}

func TestServeOverTLSOrNot(t *testing.T) {
	stopAtOnce(t)
	app, _ := loggedApp()
	other := http.NotFoundHandler()
	srv := &http.Server{Addr: "127.0.0.1:0", Handler: other, TLSConfig: &tls.Config{}, ReadHeaderTimeout: time.Second}
	if err := app.Serve(srv); err != nil {
		t.Errorf("a TLSConfig without certificates is served in the clear: %v", err)
	}
	if srv.Handler != http.Handler(app) {
		t.Errorf("the server answers with %T", srv.Handler)
	}

	// The server ends by itself here: no signal comes that could be first. A
	// port that is a name is looked up, which takes long on macOS.
	notifySignals = func(chan<- os.Signal, ...os.Signal) {}
	for name, cfg := range map[string]*tls.Config{
		"none":        nil,
		"empty":       {},
		"certificate": {Certificates: []tls.Certificate{{}}},
	} {
		srv := &http.Server{Addr: "127.0.0.1:99999", TLSConfig: cfg, ReadHeaderTimeout: time.Second}
		if err := app.Serve(srv); err == nil {
			t.Errorf("%s: an address that is none", name)
		}
	}
}

func TestLookingUpWhatIsNotThere(t *testing.T) {
	if _, ok := Get[int](nil); ok {
		t.Error("nil")
	}
	app, _ := loggedApp()
	c := &Ctx{app: app}
	if v, ok := Get[int](c); ok || v != 0 {
		t.Errorf("%v %v", v, ok)
	}
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Error("MustGet of what is not there")
			}
		}()
		MustGet[int](c)
	}()
	Provide(app, 3)
	if v, ok := Get[int](c); !ok || v != 3 {
		t.Errorf("%v %v", v, ok)
	}
	Provide(app, 4) // a lock left behind by Get would hold this for ever
}

func TestAnswersOutsideTheRoutes(t *testing.T) {
	app, _ := loggedApp()
	app.Use(func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error { c.MarkAuthenticated(); return next(c) }
	})
	app.Handle("ZAP", "/z", func(*Ctx) error { return NewError(418, "teapot") }, RequireAuth())
	app.Handle("GET", "/{rest...}", func(c *Ctx) error { return c.Text(200, "all") })
	app.Handle("OPTIONS", "/{rest...}", func(c *Ctx) error { return c.Text(200, "all") })
	ask := func(method, target string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/", nil)
		r.RequestURI, r.URL.Path = target, target
		app.ServeHTTP(w, r)
		return w
	}
	if w := ask("ZAP", "/z"); w.Code != 418 {
		t.Errorf("the error of a route with RequireAuth: %d", w.Code)
	}
	if w := ask("OPTIONS", "*"); w.Code != 400 || !strings.Contains(w.Body.String(), "request target *") {
		t.Errorf("OPTIONS *: %d %s", w.Code, w.Body)
	}
	if w := ask("POST", "/a"); w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD, OPTIONS" {
		t.Errorf("405: %d %v", w.Code, w.Header())
	}
	bare, _ := loggedApp()
	w := httptest.NewRecorder()
	bare.ServeHTTP(w, httptest.NewRequest("GET", "/none", nil))
	if _, has := w.Header()["Allow"]; w.Code != 404 || has {
		t.Errorf("404: %d %v", w.Code, w.Header())
	}
}
