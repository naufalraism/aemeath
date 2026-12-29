package aemeath_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/jobs"
	"github.com/naufalraism/aemeath/session"
)

// An option that is set is used, one that is not has its default. No option is
// ignored without a word.
func TestEveryOptionCounts(t *testing.T) {
	ask := func(app *aemeath.App, r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	ok := func(c *aemeath.Ctx) error { return c.Text(200, "ok") }

	preflight := func(cfg aemeath.CORSConfig) http.Header {
		cfg.AllowOrigins = []string{"https://a.example"}
		app := aemeath.New()
		app.Use(aemeath.CORS(cfg))
		app.Handle("GET", "/", ok)
		r := httptest.NewRequest("OPTIONS", "/", nil)
		r.Header.Set("Origin", "https://a.example")
		r.Header.Set("Access-Control-Request-Method", "GET")
		return ask(app, r).Header()
	}
	mine := preflight(aemeath.CORSConfig{AllowMethods: []string{"PATCH"}, AllowHeaders: []string{"X-One"}, MaxAge: 5})
	if m, h, a := mine.Get("Access-Control-Allow-Methods"), mine.Get("Access-Control-Allow-Headers"), mine.Get("Access-Control-Max-Age"); m != "PATCH" || h != "X-One" || a != "5" {
		t.Errorf("CORS: %q %q %q", m, h, a)
	}
	def := preflight(aemeath.CORSConfig{})
	if m, h, a := def.Get("Access-Control-Allow-Methods"), def.Get("Access-Control-Allow-Headers"), def.Get("Access-Control-Max-Age"); !strings.Contains(m, "DELETE") || !strings.Contains(h, "Content-Type") || a != "86400" {
		t.Errorf("CORS by default: %q %q %q", m, h, a)
	}
	if h := preflight(aemeath.CORSConfig{MaxAge: -1}); h.Get("Access-Control-Max-Age") != "" {
		t.Errorf("CORS without Max-Age: %v", h)
	}

	for _, c := range []struct {
		cfg  csrf.Config
		h, f string // the names that work
	}{{csrf.Config{}, "X-CSRF-Token", "csrf_token"}, {csrf.Config{Header: "X-Mine", FormField: "mine"}, "X-Mine", "mine"}} {
		c.cfg.Insecure = true
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}), csrf.Middleware(c.cfg))
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, csrf.Token(c)) })
		app.Handle("POST", "/", ok)
		first := ask(app, httptest.NewRequest("GET", "/", nil))
		send := func(header, field string) int {
			r := httptest.NewRequest("POST", "/", strings.NewReader(url.Values{field: {first.Body.String()}}.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(first.Result().Cookies()[0])
			if header != "" {
				r.Header.Set(header, first.Body.String())
			}
			return ask(app, r).Code
		}
		for _, name := range []string{"X-CSRF-Token", "X-Mine"} {
			if code := send(name, "other"); (code == 200) != (name == c.h) {
				t.Errorf("csrf %+v: header %s: %d", c.cfg, name, code)
			}
		}
		for _, name := range []string{"csrf_token", "mine"} {
			if code := send("", name); (code == 200) != (name == c.f) {
				t.Errorf("csrf %+v: field %s: %d", c.cfg, name, code)
			}
		}
	}

	for want, cfg := range map[string]session.Config{
		"aemeath_session Path=/; Max-Age=86400; HttpOnly; SameSite=Lax":                     {Insecure: true},
		"mine Path=/app; Domain=example.com; Max-Age=60; HttpOnly; Secure; SameSite=Strict": {CookieName: "mine", Path: "/app", Domain: "example.com", TTL: time.Minute, SameSite: http.SameSiteStrictMode},
		"mine Path=/; Max-Age=86400; HttpOnly; Secure; SameSite=None":                       {CookieName: "mine", SameSite: http.SameSiteNoneMode},
	} {
		cfg.Store = session.NewMemoryStore()
		app := aemeath.New()
		app.Use(session.Middleware(cfg))
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { session.From(c).Set("a", 1); return nil })
		got := ask(app, httptest.NewRequest("GET", "/", nil)).Header().Get("Set-Cookie")
		name, rest, _ := strings.Cut(got, "=")
		_, attrs, _ := strings.Cut(rest, "; ")
		if name+" "+attrs != want {
			t.Errorf("cookie %q\nwant   %q", name+" "+attrs, want)
		}
	}

	for name, wrong := range map[string]func(){
		"job timeout": func() { jobs.New(jobs.WithJobTimeout(-1)) }, "workers": func() { jobs.New(jobs.WithWorkers(0)) }, "queue": func() { jobs.New(jobs.WithQueueSize(0)) },
		"retries": func() { jobs.New(jobs.WithRetries(-1)) }, "backoff": func() { jobs.New(jobs.WithBackoff(nil)) }, "every": func() { _ = jobs.New().Every(time.Second, nil) },
		"session store": func() { session.Middleware(session.Config{}) }, "cookie name": func() { session.Middleware(session.Config{Store: session.NewMemoryStore(), CookieName: "a b"}) },
		"csrf cookie": func() { csrf.Middleware(csrf.Config{Cookie: "a=b"}) }, "cookie of nothing": func() { session.Middleware(session.Config{Store: session.NewMemoryStore(), CookieName: "é"}) },
	} {
		if refusal(wrong) == "" {
			t.Errorf("%s: a value that cannot work is accepted", name)
		}
	}
	if err := jobs.New(jobs.WithLogger(nil)).Enqueue(nil); err == nil {
		t.Error("a nil job is queued")
	}
}
