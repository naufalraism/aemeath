package session_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// visitor calls app with one cookie jar of its own.
type visitor struct {
	app *aemeath.App
	sid string
}

func (v *visitor) do(method, path string) (int, string) {
	r := httptest.NewRequest(method, path, nil)
	if v.sid != "" {
		r.AddCookie(&http.Cookie{Name: "aemeath_session", Value: v.sid})
	}
	w := httptest.NewRecorder()
	v.app.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.Name == "aemeath_session" {
			v.sid = c.Value
		}
	}
	return w.Code, w.Body.String()
}

// slowApp has a /slow route that waits in the middle, as a request does
// whose body arrives slowly.
func slowApp(store session.Store) (app *aemeath.App, started, goOn chan struct{}) {
	started, goOn = make(chan struct{}), make(chan struct{})
	app = aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("POST", "/login/{user}", func(c *aemeath.Ctx) error {
		return session.From(c).Login(c.Context(), "user", c.Param("user"))
	})
	app.Handle("POST", "/set/{key}", func(c *aemeath.Ctx) error { session.From(c).Set(c.Param("key"), "yes"); return nil })
	app.Handle("GET", "/get/{key}", func(c *aemeath.Ctx) error { return c.Text(200, session.From(c).String(c.Param("key"))) })
	app.Handle("POST", "/logout", func(c *aemeath.Ctx) error { session.From(c).Destroy(); return nil })
	app.Handle("POST", "/others", func(c *aemeath.Ctx) error { return session.From(c).LogoutOthers(c.Context()) })
	app.Handle("POST", "/slow/{what}", func(c *aemeath.Ctx) error {
		s := session.From(c)
		s.Set("draft", "yes")
		started <- struct{}{}
		<-goOn
		switch c.Param("what") {
		case "renew":
			return s.Renew(c.Context())
		case "others":
			return s.LogoutOthers(c.Context())
		}
		return s.Login(c.Context(), "user", "bob")
	})
	return app, started, goOn
}

func (v *visitor) want(t *testing.T, who, key, want string) {
	t.Helper()
	if _, got := v.do("GET", "/get/"+key); got != want {
		t.Errorf("%s: %s is %q, want %q", who, key, got, want)
	}
}

func TestARunningRequestDoesNotCarryAnEndedSessionOn(t *testing.T) {
	for _, what := range []string{"renew", "others"} {
		for _, end := range []string{"/logout", "/others"} {
			t.Run(what+" after "+end, func(t *testing.T) {
				app, started, goOn := slowApp(session.NewMemoryStore())
				thief, owner := &visitor{app: app}, &visitor{app: app}
				thief.do("POST", "/login/ann")
				owner.do("POST", "/login/ann")
				if end == "/logout" {
					owner.sid = thief.sid // the same session, stolen
				}
				code := make(chan int)
				go func() { c, _ := thief.do("POST", "/slow/"+what); code <- c }()
				<-started
				owner.do("POST", end)
				goOn <- struct{}{}
				if c := <-code; c != 401 {
					t.Errorf("the running request got %d, want 401", c)
				}
				thief.want(t, "the thief", "user", "")
				if end == "/others" {
					owner.want(t, "the owner", "user", "ann")
				}
			})
		}
	}
}

// A login that arrives after the session ended is a new one: it works, and
// takes nothing over from the ended session.
func TestLoginAfterTheSessionEndedStartsFresh(t *testing.T) {
	app, started, goOn := slowApp(session.NewMemoryStore())
	v := &visitor{app: app}
	v.do("POST", "/login/bob")
	v.do("POST", "/set/role")
	other := &visitor{app: app, sid: v.sid}
	code := make(chan int)
	go func() { c, _ := v.do("POST", "/slow/login"); code <- c }()
	<-started
	other.do("POST", "/logout")
	goOn <- struct{}{}
	if c := <-code; c != 200 {
		t.Fatalf("login: %d", c)
	}
	v.want(t, "after the login", "user", "bob")
	v.want(t, "after the login", "role", "")
	v.want(t, "after the login", "draft", "yes") // set by the request that logged in
}
