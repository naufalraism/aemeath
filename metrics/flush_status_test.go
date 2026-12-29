package metrics_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
)

// The client had the 200 of the flush, and the error after it was counted as
// a 500 that nobody got.
func TestStatusOfAFlushedAnswer(t *testing.T) {
	reg := metrics.New()
	app := aemeath.New()
	app.Use(reg.Middleware())
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error {
		if err := http.NewResponseController(c.W).Flush(); err != nil {
			return err
		}
		return errors.New("too late")
	})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if want := `http_requests_total{method="GET",route="/x",status="200"} 1`; rec.Code != 200 || !strings.Contains(reg.Render(), want) {
		t.Errorf("the client got %d; no line %s in\n%s", rec.Code, want, reg.Render())
	}
}
