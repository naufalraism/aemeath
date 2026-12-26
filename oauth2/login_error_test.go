package oauth2_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oauth2"
	"github.com/naufalraism/aemeath/session"
)

// errors.Is(err, ErrLogin) was always false: Complete only put its text in
// the message, so an app could not send the visitor back to the login page.
func TestErrLoginIsRecognized(t *testing.T) {
	gh := newPKCEProvider(t).plugin("gh")
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/login/gh", gh.Begin)
	app.Handle("GET", "/callback/gh", func(c *aemeath.Ctx) error {
		_, err := gh.Complete(c)
		if !errors.Is(err, oauth2.ErrLogin) {
			t.Errorf("errors.Is(%v, ErrLogin) is false", err)
		}
		var he *aemeath.HTTPError
		if !errors.As(err, &he) || he.Code != 401 || aemeath.AsHTTPError(err).Code != 401 {
			t.Errorf("%v is not a 401 any more", err)
		}
		return err
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, query := range []string{"state=forged&code=x", "error=access_denied", "state=%s&code=stolen"} {
		state := begin(t, srv, client, "gh").Query().Get("state")
		if query == "state=%s&code=stolen" {
			query = "state=" + url.QueryEscape(state) + "&code=stolen"
		}
		if code, body := callback(t, srv, client, "gh", query); code != 401 {
			t.Errorf("%s: %d %s", query, code, body)
		}
	}
}

// A wrong client secret or token URL gave "code exchange failed" and nothing
// in the log, so nobody could tell why no login worked.
func TestFailedExchangeIsLogged(t *testing.T) {
	gh := newPKCEProvider(t).plugin("gh")
	var log bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/login/gh", gh.Begin)
	app.Handle("GET", "/callback/gh", func(c *aemeath.Ctx) error { _, err := gh.Complete(c); return err })
	srv := httptest.NewServer(app)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	state := begin(t, srv, client, "gh").Query().Get("state")
	_, body := callback(t, srv, client, "gh", "state="+url.QueryEscape(state)+"&code=stolen")
	if strings.Contains(body, "invalid_grant") {
		t.Errorf("the visitor sees the cause: %s", body)
	}
	for _, want := range []string{"login failed", "provider=gh", "invalid_grant"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log lacks %q: %s", want, log.String())
		}
	}
	if strings.Contains(log.String(), "client-secret") || strings.Contains(log.String(), "stolen") {
		t.Errorf("the log shows the client secret or the code: %s", log.String())
	}
}
