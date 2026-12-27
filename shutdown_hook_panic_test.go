package aemeath_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// in the last one.
func TestAShutdownHookThatPanicsDoesNotStopTheOthers(t *testing.T) {
	var logs bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	closed := false
	app.OnShutdownLast(func(context.Context) error { closed = true; return nil })
	app.OnShutdown(func(context.Context) error { panic("boom") })
	srv := app.NewServer("127.0.0.1:0")
	go func() { time.Sleep(50 * time.Millisecond); _ = srv.Close() }()
	if err := app.Serve(srv); err != nil {
		t.Fatal(err)
	}
	if !closed || !strings.Contains(logs.String(), "boom") || !strings.Contains(logs.String(), "shutdown_hook_panic_test.go") {
		t.Errorf("closed %v, logged %s", closed, logs.String())
	}
}
