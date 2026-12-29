package oauth2_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	xoauth2 "golang.org/x/oauth2"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oauth2"
	"github.com/naufalraism/aemeath/session"
)

type noDelete struct{ session.Store }

func (noDelete) Delete(context.Context, string) error { return errors.New("the store is down") }

// Nobody is logged in when the provider does not say who it is, or the session
// cannot get its new id.
func TestALoginThatCannotEnd(t *testing.T) {
	for name, c := range map[string]struct {
		code  int
		info  string
		store session.Store
		want  int
	}{
		"ann":        {200, `{"id":7}`, session.NewMemoryStore(), 200},
		"401":        {401, `{"id":7}`, session.NewMemoryStore(), 500},
		"204":        {204, ``, session.NewMemoryStore(), 500},
		"no JSON":    {200, `<html>`, session.NewMemoryStore(), 500},
		"empty":      {200, ``, session.NewMemoryStore(), 500},
		"a list":     {200, `[]`, session.NewMemoryStore(), 500},
		"null":       {200, `null`, session.NewMemoryStore(), 500},
		"nobody":     {200, `{}`, session.NewMemoryStore(), 500},
		"no renewal": {200, `{"id":7}`, noDelete{session.NewMemoryStore()}, 500},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/token" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"access_token":"a","token_type":"Bearer"}`)
				return
			}
			w.WriteHeader(c.code)
			_, _ = io.WriteString(w, c.info)
		}))
		p := oauth2.New(oauth2.Config{Name: "x", UserInfoURL: srv.URL + "/me", OAuth2: &xoauth2.Config{ClientID: "c", RedirectURL: "http://127.0.0.1/cb", Endpoint: xoauth2.Endpoint{AuthURL: srv.URL + "/auth", TokenURL: srv.URL + "/token"}}, HTTPClient: &http.Client{Timeout: 5 * time.Second}})
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(session.Middleware(session.Config{Store: c.store, Insecure: true}))
		app.Handle("GET", "/none", func(c *aemeath.Ctx) error {
			if p, ok := oauth2.From(c, "x"); ok || p != nil {
				t.Error("a provider nobody registered")
			}
			return nil
		})
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/none", nil))
		app.Handle("GET", "/login", p.Begin)
		app.Handle("GET", "/cb", func(c *aemeath.Ctx) error {
			login, err := p.Complete(c)
			if err != nil {
				return err
			}
			return c.JSON(200, login.User)
		})
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
		to, _ := url.Parse(w.Header().Get("Location"))
		r := httptest.NewRequest("GET", "/cb?code=x&state="+to.Query().Get("state"), nil)
		for _, ck := range w.Result().Cookies() {
			r.AddCookie(ck)
		}
		w = httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != c.want || w.Code == 200 && strings.TrimSpace(w.Body.String()) != c.info {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, c.want)
		}
		srv.Close()
	}
}
