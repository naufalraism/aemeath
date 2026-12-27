package aemeath_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/aetest"
)

// Things that work and that no test would have missed.

func TestEverySecurityHeader(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.SecurityHeaders())
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return nil })
	srv := httptest.NewTLSServer(app)
	defer srv.Close()
	res, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	for k, want := range map[string]string{
		"X-Frame-Options": "DENY", "X-Content-Type-Options": "nosniff", "X-XSS-Protection": "0", "Referrer-Policy": "no-referrer",
		"Cross-Origin-Resource-Policy": "same-origin", "Strict-Transport-Security": "max-age=31536000; includeSubDomains",
	} {
		if got := res.Header.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
}

func TestHeadersOfCORSAndStreams(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.CORS(aemeath.CORSConfig{AllowOrigins: []string{"https://a.example"}, ExposeHeaders: []string{"X-Total", "X-Page"}}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		s, err := c.SSE()
		if err != nil {
			return err
		}
		return s.Send("", 1)
	})
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Origin", "https://a.example")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if e, c := w.Header().Get("Access-Control-Expose-Headers"), w.Header().Get("Cache-Control"); e != "X-Total, X-Page" || c != "no-cache" {
		t.Errorf("exposed %q, Cache-Control %q", e, c)
	}
}

// Only what the server did not expect is an internal error in the log, and
// only a deadline is a 504.
func TestWhatErrorsBecome(t *testing.T) {
	var logs bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	app.Use(aemeath.Timeout(20 * time.Millisecond))
	for path, err := range map[string]error{
		"/404": aemeath.NotFound("x"), "/499": context.Canceled, "/413": &http.MaxBytesError{Limit: 5}, "/500": errors.New("broken"),
	} {
		app.Handle("GET", path, func(*aemeath.Ctx) error { return err })
	}
	app.Handle("GET", "/504", func(c *aemeath.Ctx) error { <-c.Context().Done(); return errors.New("the query was stopped") })
	app.Handle("GET", "/sent", func(c *aemeath.Ctx) error { c.W.WriteHeader(202); return errors.New("after the answer") })
	for path, c := range map[string]struct {
		code int
		log  string
	}{
		"/404": {404, ""}, "/499": {499, ""}, "/413": {413, ""}, "/504": {504, ""},
		"/500": {500, "internal error"}, "/sent": {202, "after the response was sent"},
	} {
		logs.Reset()
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != c.code || (c.log == "") != (logs.Len() == 0) || !strings.Contains(logs.String(), c.log) {
			t.Errorf("%s: %d, logged %q; want %d and %q", path, w.Code, logs.String(), c.code, c.log)
		}
		if path == "/sent" && w.Body.Len() != 0 {
			t.Errorf("%s: an error was written behind the answer: %s", path, w.Body)
		}
	}
}

// An input that is not a struct is the whole body.
func TestTheClientSendsAListAsTheBody(t *testing.T) {
	app := aemeath.New()
	sum := aemeath.POST(app, "/sum", func(_ *aemeath.Ctx, in []int) (int, error) {
		n := 0
		for _, i := range in {
			n += i
		}
		return n, nil
	})
	if got, err := sum.Call(t.Context(), aetest.NewClient(app), []int{1, 2, 3}); err != nil || got != 6 {
		t.Errorf("%v, %v", got, err)
	}
}

// A JSON answer without a body has none, whatever the value.
func TestStatusesWithoutABody(t *testing.T) {
	app := aemeath.New()
	app.Handle("GET", "/204", func(c *aemeath.Ctx) error { return c.JSON(204, "x") })
	app.Handle("GET", "/304", func(c *aemeath.Ctx) error { return c.JSON(304, "x") })
	for path, code := range map[string]int{"/204": 204, "/304": 304} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != code || w.Body.Len() != 0 {
			t.Errorf("%s: %d %q", path, w.Code, w.Body)
		}
	}
}
