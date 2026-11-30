package metrics_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
)

// Any client can pick the method of its request. Unknown methods on
// unmatched paths share one label, so they cannot use up the series limit
// and push real routes into the overflow series.
func TestRandomMethodsCannotFillTheSeriesLimit(t *testing.T) {
	reg := metrics.New()
	app := aemeath.New()
	app.Use(reg.Middleware())
	app.Handle("GET", "/ok", func(c *aemeath.Ctx) error { return nil })
	app.Handle("PROPFIND", "/dav", func(c *aemeath.Ctx) error { return nil })
	for i := range 2100 {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(fmt.Sprintf("M%d", i), "/nothing", nil))
	}
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/ok", nil))
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("PROPFIND", "/dav", nil))
	out := reg.Render()
	for _, want := range []string{
		`http_requests_total{method="GET",route="/ok",status="200"} 1`,
		`http_requests_total{method="PROPFIND",route="/dav",status="200"} 1`, // a registered method keeps its name
		`http_requests_total{method="OTHER",route="unmatched",status="404"} 2100`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, `method="M1"`) {
		t.Error("a made-up method got its own series")
	}
}
