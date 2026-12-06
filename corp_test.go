package aemeath_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
)

// OWASP ZAP flagged every response for a missing Cross-Origin-Resource-Policy
// header. SecurityHeaders now sends "same-origin": another site can no longer
// load a response with <img>, <script> and the like. Requests made with CORS
// (fetch from an allowed origin) are not affected by it, and one route can
// still opt out by setting the header itself.
func TestSecurityHeadersSendCrossOriginResourcePolicy(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.SecurityHeaders())
	aemeath.GET(app, "/a", func(c *aemeath.Ctx, _ struct{}) (map[string]string, error) {
		return map[string]string{"ok": "1"}, nil
	})
	aemeath.GET(app, "/avatar", func(c *aemeath.Ctx, _ struct{}) (map[string]string, error) {
		c.W.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
		return map[string]string{"ok": "1"}, nil
	})
	get := func(path string) http.Header {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Header()
	}
	if v := get("/a").Get("Cross-Origin-Resource-Policy"); v != "same-origin" {
		t.Errorf("Cross-Origin-Resource-Policy %q, want same-origin", v)
	}
	if v := get("/avatar").Values("Cross-Origin-Resource-Policy"); len(v) != 1 || v[0] != "cross-origin" {
		t.Errorf("a route that sets its own policy got %q", v)
	}
	if v := get("/nope").Get("Cross-Origin-Resource-Policy"); v != "same-origin" {
		t.Errorf("404: Cross-Origin-Resource-Policy %q", v)
	}
}
