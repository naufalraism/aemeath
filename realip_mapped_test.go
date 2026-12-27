package aemeath_test

import (
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
)

// ::ffff:10.0.0.1 is how a dual-stack server writes 10.0.0.1. Such a trusted
// proxy was accepted at startup and then never matched.
func TestRealIPTrustsMappedAddresses(t *testing.T) {
	for _, trusted := range []string{"10.0.0.1", "::ffff:10.0.0.1", "::ffff:10.0.0.0/104"} {
		app := aemeath.New()
		app.Use(aemeath.RealIP(trusted))
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, c.R.RemoteAddr) })
		for peer, want := range map[string]string{
			"10.0.0.1:5": "8.8.8.8:5", "[::ffff:10.0.0.1]:5": "8.8.8.8:5", "11.0.0.1:5": "11.0.0.1:5", "[2001:db8::1]:5": "[2001:db8::1]:5",
		} {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = peer
			r.Header.Set("X-Forwarded-For", "8.8.8.8")
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if w.Body.String() != want {
				t.Errorf("RealIP(%q), from %s: %s, want %s", trusted, peer, w.Body, want)
			}
		}
	}
}
