package tracing_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/tracing"
)

// The client had the 200 of the flush, and the error after it was traced as a
// 500 that nobody got.
func TestStatusOfAFlushedAnswer(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.Use(tr.Middleware())
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error {
		if err := http.NewResponseController(c.W).Flush(); err != nil {
			return err
		}
		return errors.New("too late")
	})
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	if err := tr.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(col.spans()); !strings.Contains(string(b), `"http.response.status_code","value":{"stringValue":"200"}`) {
		t.Errorf("%s", b)
	}
}

// A flush that the connection does not support has sent nothing: the client
// gets the error of the handler, and the span has its status.
func TestStatusAfterAnUnsupportedFlush(t *testing.T) {
	col := newCollector(t, 200)
	tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: col.srv.URL})
	app := aemeath.New()
	app.Use(tr.Middleware())
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error { return http.NewResponseController(c.W).Flush() })
	w := httptest.NewRecorder()
	http.TimeoutHandler(app, time.Minute, "").ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if err := tr.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(col.spans()); w.Code != 500 || !strings.Contains(string(b), `"http.response.status_code","value":{"stringValue":"500"}`) {
		t.Errorf("%d %s", w.Code, b)
	}
}
