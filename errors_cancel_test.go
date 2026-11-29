package aemeath_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A handler that fails because its client left (context.Canceled, maybe
// wrapped by a database driver) is not a server error.
func TestCanceledIsClientClosedRequest(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{context.Canceled, aemeath.StatusClientClosedRequest},
		{fmt.Errorf("query users: %w", context.Canceled), aemeath.StatusClientClosedRequest},
		{context.DeadlineExceeded, http.StatusInternalServerError}, // a server-side timeout stays a 500
		{errors.New("boom"), http.StatusInternalServerError},
		{aemeath.NotFound("x"), http.StatusNotFound},
	}
	for _, tc := range cases {
		if got := aemeath.AsHTTPError(tc.err).Code; got != tc.want {
			t.Errorf("AsHTTPError(%v).Code = %d, want %d", tc.err, got, tc.want)
		}
	}
}

// What the comments of AsHTTPError and StatusClientClosedRequest say.
func TestAsHTTPErrorAndTheClientClosedStatusDoWhatTheirCommentsSay(t *testing.T) {
	if he := aemeath.AsHTTPError(&http.MaxBytesError{Limit: 10}); he.Code != 413 {
		t.Errorf("a MaxBytesError became %d, want 413", he.Code)
	}
	app := aemeath.New()
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error { return context.Canceled })
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != aemeath.StatusClientClosedRequest || !strings.Contains(rec.Body.String(), "client closed request") {
		t.Errorf("a cancelled handler with the client still there: %d %q, want 499", rec.Code, rec.Body.String())
	}
}
