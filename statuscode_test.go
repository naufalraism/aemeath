package aemeath_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// An HTTPError with a status net/http cannot send (0, 99, 1000) made it
// panic while writing the error, Recover or not: the connection was cut and
// the client got nothing. A 1xx is not a final status either. Such an error
// is now a 500, with the mistake in the log.
func TestAnErrorWithAnInvalidStatusBecomesA500(t *testing.T) {
	for _, code := range []int{0, 99, 103, 1000} {
		var log bytes.Buffer
		app := aemeath.New()
		app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
		app.Handle("GET", "/x", func(c *aemeath.Ctx) error { return aemeath.NewError(code, "boom") })
		srv := httptest.NewServer(app)
		resp, err := http.Get(srv.URL + "/x")
		srv.Close()
		if err != nil {
			t.Errorf("code %d: the client got no response: %v", code, err)
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 500 {
			t.Errorf("code %d: client got %d, want 500", code, resp.StatusCode)
		}
		if !strings.Contains(log.String(), fmt.Sprintf("invalid status %d", code)) {
			t.Errorf("code %d: the log does not name the invalid status:\n%s", code, log.String())
		}
	}
}

// Status sets the status of every successful response of a route, so a code
// net/http cannot send would break every request: it is refused when the
// route is registered.
func TestStatusRefusesACodeThatIsNotAFinalStatus(t *testing.T) {
	h := func(c *aemeath.Ctx, _ struct{}) (struct{}, error) { return struct{}{}, nil }
	for _, code := range []int{0, 99, 100, 199, 600, 1000} {
		msg := panicMessage(func() { aemeath.GET(aemeath.New(), "/x", h, aemeath.Status(code)) })
		if !strings.Contains(msg, fmt.Sprintf("Status(%d)", code)) {
			t.Errorf("Status(%d): panic %q, want one naming it", code, msg)
		}
	}
	for _, code := range []int{200, 201, 204, 302, 599} {
		if msg := panicMessage(func() { aemeath.GET(aemeath.New(), "/x", h, aemeath.Status(code)) }); msg != "" {
			t.Errorf("Status(%d) refused: %s", code, msg)
		}
	}
}
