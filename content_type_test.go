package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A body without a Content-Type was read as JSON. A page of another site can
// send exactly that with the visitor's cookies and without a CORS preflight,
// so an app that checks a login cookie of its own had no protection there.
func TestJSONBodyNeedsItsContentType(t *testing.T) {
	type in struct {
		Name string `json:"name"`
	}
	ran := 0
	app := aemeath.New()
	aemeath.POST(app, "/x", func(c *aemeath.Ctx, v in) (string, error) { ran++; return v.Name, nil })
	for _, tc := range []struct {
		contentType, body string
		want              int
	}{
		{"", `{"name":"a"}`, 415},
		{"text/plain", `{"name":"a"}`, 415},
		{"application/x-www-form-urlencoded", `{"name":"a"}`, 415},
		{"nonsense/", `{"name":"a"}`, 415},
		{"application/json", `{"name":"a"}`, 200},
		{"application/json; charset=utf-8", `{"name":"a"}`, 200},
		{"application/merge-patch+json", `{"name":"a"}`, 200},
		{"", "", 200}, // no body, nothing to name
	} {
		before := ran
		r := httptest.NewRequest("POST", "/x", strings.NewReader(tc.body))
		if tc.contentType != "" {
			r.Header.Set("Content-Type", tc.contentType)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.want || (ran > before) != (tc.want == 200) {
			t.Errorf("Content-Type %q, body %q: %d (handler ran: %v), want %d", tc.contentType, tc.body, w.Code, ran > before, tc.want)
		}
	}
}
