package tracing_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/tracing"
)

type brokenTransport struct{}

func (brokenTransport) RoundTrip(*http.Request) (*http.Response, error) { panic("a bug") }

// The spans are sent on a goroutine, where a panic ended the whole server.
func TestPanicWhileSendingSpans(t *testing.T) {
	tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: "http://collector.example.com", HTTPClient: &http.Client{Transport: brokenTransport{}}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := range 2 { // the exporter goes on after the first
		_, s := tr.Start(ctx, "work")
		s.End()
		if err := tr.Flush(ctx); err != nil || tr.Dropped() != uint64(i+1) {
			t.Fatalf("round %d: %v, dropped %d", i, err, tr.Dropped())
		}
	}
	if err := tr.Shutdown(ctx); err != nil {
		t.Error(err)
	}
}
