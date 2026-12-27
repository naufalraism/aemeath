package aemeath_test

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// dependency the healthy ones were reported as failed too.
func TestAReadyCheckDoesNotTakeTheTimeOfTheOthers(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.EnableHealth()
	app.AddReadyCheck("slow", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	app.AddReadyCheck("panics", func(context.Context) error { panic("boom") })
	app.AddReadyCheck("leaves", func(context.Context) error { runtime.Goexit(); return nil })
	app.AddReadyCheck("healthy", func(ctx context.Context) error {
		select {
		case <-time.After(20 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	w := httptest.NewRecorder()
	start := time.Now()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if want := `{"checks":{"healthy":"ok","leaves":"failed","panics":"failed","slow":"failed"},"status":"unavailable"}`; strings.TrimSpace(w.Body.String()) != want || w.Code != 503 {
		t.Errorf("%d %s, want 503 %s", w.Code, w.Body, want)
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("took %v", took)
	}
}
