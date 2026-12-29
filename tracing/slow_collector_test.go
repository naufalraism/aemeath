package tracing_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/tracing"
)

// A collector that does not answer holds nobody longer than they said.
func TestFlushAndShutdownKeepToTheirTime(t *testing.T) {
	release := make(chan struct{})
	got := make(chan struct{}, 9)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got <- struct{}{}; <-release }))
	defer srv.Close()
	tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: srv.URL, BatchSize: 1, HTTPClient: &http.Client{Timeout: time.Minute}, Logger: slog.New(slog.DiscardHandler)})
	short := func() context.Context {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		t.Cleanup(cancel)
		return ctx
	}
	if err := tr.Flush(short()); err != nil {
		t.Errorf("nothing to flush: %v", err)
	}
	_, s := tr.Start(t.Context(), "a")
	s.End()
	<-got // the exporter waits for the collector now
	if err := tr.Flush(short()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Flush while an export hangs: %v", err)
	}
	waits := make(chan error, 1)
	go func() { waits <- tr.Flush(t.Context()) }()
	time.Sleep(20 * time.Millisecond)
	if err := tr.Shutdown(short()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown while an export hangs: %v", err)
	}
	if err := <-waits; err != nil {
		t.Errorf("a Flush that Shutdown came before: %v", err)
	}
	if err := tr.Shutdown(short()); err != nil {
		t.Errorf("a second Shutdown: %v", err)
	}
	close(release)

	// The export itself hangs, not the one before it.
	hold := make(chan struct{})
	srv2 := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got <- struct{}{}; <-hold }))
	defer srv2.Close()
	tr = tracing.New(tracing.Config{ServiceName: "x", Endpoint: srv2.URL, FlushInterval: time.Hour, HTTPClient: &http.Client{Timeout: time.Minute}, Logger: slog.New(slog.DiscardHandler)})
	_, s = tr.Start(t.Context(), "a")
	s.End()
	if err := tr.Flush(short()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Flush of an export that hangs: %v", err)
	}
	close(hold)
	if err := tr.Flush(t.Context()); err != nil {
		t.Error(err)
	}
	if err := tr.Shutdown(t.Context()); err != nil {
		t.Error(err)
	}
}

// About half of the traces are kept with a ratio of a half, and a child goes
// with its parent.
func TestTheShareOfTraces(t *testing.T) {
	for ratio, want := range map[float64][2]int{1: {2000, 2000}, .5: {800, 1200}, 1e-9: {0, 1}} {
		tr := tracing.New(tracing.Config{ServiceName: "x", SampleRatio: ratio})
		kept := 0
		for range 2000 {
			ctx, a := tr.Start(t.Context(), "a")
			_, b := tr.Start(ctx, "b")
			flag := func(s *tracing.Span) string { h := s.Traceparent(); return h[len(h)-2:] }
			if flag(a) != flag(b) || a.Traceparent()[:35] != b.Traceparent()[:35] || a.Traceparent() == b.Traceparent() {
				t.Fatalf("%s then %s", a.Traceparent(), b.Traceparent())
			}
			if flag(a) == "01" {
				kept++
			}
		}
		if kept < want[0] || kept > want[1] {
			t.Errorf("ratio %v kept %d of 2000", ratio, kept)
		}
	}
}
