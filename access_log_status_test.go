package aemeath_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// The access log has the status the client got, as metrics and tracing do.
func TestTheAccessLogHasTheStatusThatWasSent(t *testing.T) {
	var logs bytes.Buffer
	app := aemeath.New()
	app.Use(aemeath.SlogLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.Handle("GET", "/late", func(c *aemeath.Ctx) error { _ = c.Text(200, "x"); return errors.New("late") })
	app.Handle("GET", "/early", func(c *aemeath.Ctx) error { return errors.New("early") })
	for path, want := range map[string]int{"/late": http.StatusOK, "/early": http.StatusInternalServerError} {
		logs.Reset()
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want || !strings.Contains(logs.String(), fmt.Sprintf("status=%d", want)) {
			t.Errorf("%s: %d, logged %s", path, w.Code, logs.String())
		}
	}
}
