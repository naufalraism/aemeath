package aemeath

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What Listen returns, and that the hooks run whatever ends the server.
func TestHowAServerEnds(t *testing.T) {
	old := notifySignals
	t.Cleanup(func() { notifySignals = old })
	broken := errors.New("the network is gone")
	for name, c := range map[string]struct {
		delay time.Duration
		steps func(signal chan<- os.Signal, ended chan<- error)
		want  error
		least time.Duration
	}{
		"at once, broken": {0, func(_ chan<- os.Signal, e chan<- error) { e <- broken }, broken, 0},
		"at once, closed": {0, func(_ chan<- os.Signal, e chan<- error) { e <- http.ErrServerClosed }, nil, 0},
		"at once, nil":    {0, func(_ chan<- os.Signal, e chan<- error) { e <- nil }, nil, 0},
		"signal":          {0, func(s chan<- os.Signal, _ chan<- error) { s <- os.Interrupt }, nil, 0},
		"signal, delay":   {100 * time.Millisecond, func(s chan<- os.Signal, _ chan<- error) { s <- os.Interrupt }, nil, 100 * time.Millisecond},
		"two signals":     {time.Minute, func(s chan<- os.Signal, _ chan<- error) { s <- os.Interrupt; s <- os.Interrupt }, nil, 0},
		"broken during the delay": {time.Minute, func(s chan<- os.Signal, e chan<- error) {
			s <- os.Interrupt
			time.Sleep(20 * time.Millisecond)
			e <- broken
		}, broken, 0},
		"closed during the delay": {time.Minute, func(s chan<- os.Signal, e chan<- error) {
			s <- os.Interrupt
			time.Sleep(20 * time.Millisecond)
			e <- http.ErrServerClosed
		}, nil, 0},
		"negative delay": {-1, func(s chan<- os.Signal, _ chan<- error) { s <- os.Interrupt }, nil, 0},
	} {
		app := New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.SetShutdownDelay(c.delay)
		hooks := ""
		app.OnShutdown(func(context.Context) error { hooks += "a"; return broken })
		app.OnShutdown(func(context.Context) error { hooks += "b"; panic("boom") })
		app.OnShutdownLast(func(context.Context) error { hooks += "z"; return nil })
		ended := make(chan error, 1)
		notifySignals = func(ch chan<- os.Signal, _ ...os.Signal) { go c.steps(ch, ended) }
		start := time.Now()
		err := app.run(&http.Server{Handler: app, ReadHeaderTimeout: time.Second}, func() error { return <-ended })
		if !errors.Is(err, c.want) || (err != nil) != (c.want != nil) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if took := time.Since(start); took < c.least || took > 10*time.Second {
			t.Errorf("%s: took %v", name, took)
		}
		if hooks != "baz" {
			t.Errorf("%s: hooks ran as %q", name, hooks)
		}
	}
}

// Files that cannot be written end the program with an error, and nothing is
// left in their place.
func TestFilesThatCannotBeWritten(t *testing.T) {
	app := New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	GET(app, "/x", func(*Ctx, struct{}) (string, error) { return "", nil })
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvTypeScriptOut, file)
	if err := app.Listen("127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "writing TypeScript to "+file) {
		t.Errorf("a file as the folder: %v", err)
	}
	out := filepath.Join(dir, "out")
	if err := os.MkdirAll(filepath.Join(out, "client.ts", "x"), 0o755); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	t.Setenv(EnvTypeScriptOut, out)
	if err := app.Listen("127.0.0.1:0"); err == nil {
		t.Error("a folder as client.ts")
	}
	if left, _ := filepath.Glob(filepath.Join(out, ".aemeath-*")); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
	t.Setenv(EnvTypeScriptOut, filepath.Join(dir, "good"))
	t.Setenv(EnvOpenAPIOut, filepath.Join(dir, "nowhere", "openapi.json"))
	if err := app.Listen("127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "writing the OpenAPI document") {
		t.Errorf("a folder that is not there: %v", err)
	}
	t.Setenv(EnvOpenAPIOut, filepath.Join(dir, "openapi.json"))
	if err := app.Listen("127.0.0.1:0"); err != nil {
		t.Error(err)
	}
	var doc struct{ Paths map[string]any }
	if b, err := os.ReadFile(filepath.Join(dir, "openapi.json")); err != nil || json.Unmarshal(b, &doc) != nil || doc.Paths["/x"] == nil {
		t.Errorf("%v %s", err, b)
	}
}

// The typed client gives back the errors of the network, not a zero value.
func TestTheClientWithoutAServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient("http://" + ln.Addr().String())
	_ = ln.Close()
	get := Endpoint[struct{}, string]{Method: "GET", Path: "/x"}
	if _, err := get.Call(t.Context(), c, struct{}{}); err == nil {
		t.Error("nobody there")
	}
	if _, err := get.Call(t.Context(), NewClient("http://a b"), struct{}{}); err == nil {
		t.Error("no address")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `"cut`)
	}))
	defer srv.Close()
	if _, err := get.Call(t.Context(), NewClient(srv.URL), struct{}{}); err == nil {
		t.Error("an answer that was cut off")
	}
}
