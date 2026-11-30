package session_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// Login renews the session id and stores the user; the browser keeps the
// cookie, and later requests read the user back. MemoryStore is for one
// process; use cache.NewSessionStore (Redis) when several servers share
// sessions.
func ExampleSession_Login() {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}))
	aemeath.POST(app, "/login", func(c *aemeath.Ctx, _ struct{}) (string, error) {
		return "logged in", session.From(c).Login(c.Context(), "user_id", 42)
	})
	aemeath.GET(app, "/me", func(c *aemeath.Ctx, _ struct{}) (int, error) {
		id := session.From(c).Int("user_id")
		if id == 0 {
			return 0, aemeath.Unauthorized("log in first")
		}
		return id, nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	show := func(res *http.Response, err error) {
		if err != nil {
			panic(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		fmt.Println(res.StatusCode, strings.TrimSpace(string(b)))
	}
	show(browser.Get(srv.URL + "/me"))
	show(browser.Post(srv.URL+"/login", "application/json", strings.NewReader("{}")))
	show(browser.Get(srv.URL + "/me"))
	// Output:
	// 401 {"error":"log in first"}
	// 200 "logged in"
	// 200 42
}
