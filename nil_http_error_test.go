package aemeath_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// Recover, and the client got none.
func TestANilHTTPErrorIsA500(t *testing.T) {
	var logs bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	app.Use(aemeath.Logger(), aemeath.Recover())
	app.Handle("GET", "/", func(*aemeath.Ctx) error { var e *aemeath.HTTPError; return e })
	app.Handle("GET", "/wrapped", func(*aemeath.Ctx) error { var e *aemeath.HTTPError; return fmt.Errorf("saving: %w", e) })
	for _, path := range []string{"/", "/wrapped"} {
		logs.Reset()
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 500 || !strings.Contains(w.Body.String(), "internal server error") || !strings.Contains(logs.String(), "nil *HTTPError") {
			t.Errorf("%s: %d %s, logged %s", path, w.Code, w.Body, logs.String())
		}
	}
}
