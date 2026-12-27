package tracing_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/tracing"
)

// A redirect took the API key to another host.
func TestTheAPIKeyIsNotRedirected(t *testing.T) {
	got := "not asked"
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Get("X-Api-Key") }))
	defer other.Close()
	collector := httptest.NewServer(http.RedirectHandler(strings.Replace(other.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect))
	defer collector.Close()
	for _, client := range []*http.Client{nil, {}} {
		var out bytes.Buffer
		tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: collector.URL, HTTPClient: client,
			Headers: map[string]string{"X-Api-Key": "secret"}, Logger: slog.New(slog.NewTextHandler(&out, nil))})
		_, span := tr.Start(t.Context(), "work")
		span.End()
		if err := tr.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got != "not asked" {
			t.Errorf("the other host was sent the key %q", got)
		}
		if tr.Dropped() != 1 || !strings.Contains(out.String(), "307") {
			t.Errorf("dropped %d, log %q; want the failure said", tr.Dropped(), &out)
		}
		if client != nil && client.CheckRedirect != nil {
			t.Error("the caller's client was changed")
		}
	}
}
