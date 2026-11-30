package tracing_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/tracing"
)

// Clients choose the method. On an unmatched path a made-up method must not
// become part of the span name, or every request could create a new span
// name in the tracing backend (as it did a metrics series before v0.22.0).
func TestMadeUpMethodsShareOneSpanName(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "svc", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.Use(tr.Middleware())
	app.Handle("PROPFIND", "/dav", func(c *aemeath.Ctx) error { return nil })
	for _, m := range []string{"M1", "M2", "GET", "PROPFIND"} {
		path := "/nothing"
		if m == "PROPFIND" {
			path = "/dav"
		}
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(m, path, nil))
	}
	if err := tr.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	var names []string
	all := ""
	for _, s := range col.spans() {
		names = append(names, s["name"].(string))
		b, _ := json.Marshal(s)
		all += string(b)
	}
	got := strings.Join(names, ",")
	if got != "_OTHER unmatched,_OTHER unmatched,GET unmatched,PROPFIND /dav" {
		t.Errorf("span names %s", got)
	}
	for _, want := range []string{
		`{"key":"http.request.method","value":{"stringValue":"_OTHER"}}`,
		`{"key":"http.request.method_original","value":{"stringValue":"M1"}}`,
		`{"key":"http.request.method","value":{"stringValue":"PROPFIND"}}`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing attribute %s", want)
		}
	}
}
