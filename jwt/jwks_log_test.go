package jwt_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/jwt"
)

// With the provider's key endpoint down, every token was "invalid or expired"
// and the log said nothing. It says so once per fetch, not once per request.
func TestJWKSFailureIsLoggedOnce(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer down.Close()
	var log bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	app.Use(jwt.Middleware(jwt.Config{JWKSURL: down.URL}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return nil })
	for range 5 {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", "Bearer eyJhbGciOiJSUzI1NiIsImtpZCI6ImEifQ.eyJzdWIiOiJ4IiwiZXhwIjo5OTk5OTk5OTk5fQ.AAAA")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 401 || strings.Contains(w.Body.String(), "503") {
			t.Fatalf("%d %s, want a 401 without the cause", w.Code, w.Body)
		}
	}
	if n := strings.Count(log.String(), "the JWKS endpoint answered 503"); n != 1 {
		t.Errorf("the failure is logged %d times in 5 requests, want once:\n%s", n, log.String())
	}
}
