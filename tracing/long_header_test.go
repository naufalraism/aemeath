package tracing_test

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/tracing"
)

// Waiting spans hold only the text they send. The trace id is a part of the
// traceparent header, which a future version may make longer, and an
// attribute may be a part of something long too.
func TestSpansDoNotHoldLongTexts(t *testing.T) {
	long := func() string { return "0af7651916cd43dd8448eb211c80319c-" + strings.Repeat("x", 60_000) }
	for name, send := range map[string]func(*aemeath.App, *http.Request){
		"traceparent": func(app *aemeath.App, r *http.Request) {
			r.Header.Set("Traceparent", "01-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01-"+strings.Repeat("x", 60_000))
			app.ServeHTTP(httptest.NewRecorder(), r)
		},
		"attribute": func(app *aemeath.App, r *http.Request) {
			r.Header.Set("X-Tenant", long())
			app.ServeHTTP(httptest.NewRecorder(), r)
		},
	} {
		t.Run(name, func(t *testing.T) {
			stuck := make(chan struct{})
			collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stuck }))
			defer collector.Close()
			defer close(stuck)
			tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: collector.URL, HTTPClient: &http.Client{Timeout: time.Second}})
			app := aemeath.New()
			app.Use(tr.Middleware())
			app.Handle("GET", "/", func(c *aemeath.Ctx) error {
				if s := c.R.Header.Get("X-Tenant"); s != "" {
					tracing.FromContext(c.Context()).SetAttr("tenant", s[:32])
					_, span := tr.Start(c.Context(), s[:32])
					span.SetAttr(s[:32], "x")
					span.End()
				}
				return nil
			})
			heap := func() int64 {
				runtime.GC()
				runtime.GC()
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				return int64(m.HeapAlloc) >> 20
			}
			before := heap()
			for range 500 {
				send(app, httptest.NewRequest("GET", "/", nil))
			}
			if grew := heap() - before; grew > 8 {
				t.Errorf("500 waiting spans hold %d MiB", grew)
			}
			runtime.KeepAlive(tr)
		})
	}
}
