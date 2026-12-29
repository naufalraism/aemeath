package csrf

import (
	"crypto/tls"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// The Origin check on its own: session.Middleware has one too, which hid that
// nothing tested this one.
func TestOriginCheckWithoutTheSessionsOwn(t *testing.T) {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true, AllowCrossOrigin: true}), Middleware(Config{Insecure: true, TrustedOrigins: []string{"https://ok.example"}}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, Token(c)) })
	for _, m := range []string{"HEAD", "OPTIONS"} {
		app.Handle(m, "/safe", func(c *aemeath.Ctx) error { return c.Text(200, "") })
	}
	app.Handle("POST", "/", func(c *aemeath.Ctx) error { return c.Text(200, "done") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	token, ck := w.Body.String(), w.Result().Cookies()[0]
	for _, c := range []struct {
		origin string
		tls    bool
		want   int
	}{
		{"", false, 200}, {"http://example.com", false, 200}, {"https://example.com", false, 200}, // behind a proxy that ends TLS
		{"https://example.com", true, 200}, {"http://example.com", true, 403},
		{"https://ok.example", false, 200}, {"http://ok.example", false, 403},
		{"https://evil.example", false, 403}, {"https://example.com.evil.example", false, 403}, {"https://example.com:8443", false, 403},
		{"null", false, 403}, {"ftp://example.com", false, 403}, {"//example.com", false, 403}, {"%zz", false, 403}, {"example.com", false, 403},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.TLS = nil
		if c.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		r.Header.Set("X-CSRF-Token", token)
		r.AddCookie(ck)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("Origin %q, TLS %v: %d, want %d", c.origin, c.tls, w.Code, c.want)
		}
	}
	for _, m := range []string{"HEAD", "OPTIONS"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(m, "/safe", nil))
		if w.Code != 200 {
			t.Errorf("%s needs a token: %d", m, w.Code)
		}
	}
}

func TestTokensThatAreNone(t *testing.T) {
	secret := enc.EncodeToString([]byte(strings.Repeat("k", secretSize)))
	good := mask([]byte(strings.Repeat("k", secretSize)))
	for _, c := range []struct {
		got, stored string
		want        bool
	}{
		{good, secret, true}, {secret, secret, true}, {"", secret, false}, {"!", secret, false}, {good + "!", secret, false},
		{good[:len(good)-4], secret, false}, {enc.EncodeToString(make([]byte, 3*secretSize)), secret, false},
		{"", "", false}, {good, "", false}, {good, "!", false}, {"!", "!", false},
		{enc.EncodeToString(make([]byte, 8)), enc.EncodeToString(make([]byte, 8)), false}, // a secret that was cut short
		{mask([]byte(strings.Repeat("x", secretSize))), secret, false},
	} {
		if got := valid(c.got, c.stored); got != c.want {
			t.Errorf("valid(%q, %q) = %v", c.got, c.stored, got)
		}
	}
}
