package oauth2_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oauth2"
	"github.com/naufalraism/aemeath/session"
)

// A callback without a login in progress has nothing to store. It made a
// session of 24 hours for every request.
func TestACallbackWithoutALoginStoresNothing(t *testing.T) {
	gh := newPKCEProvider(t).plugin("gh")
	store := session.NewMemoryStore()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("GET", "/cb", func(c *aemeath.Ctx) error { _, err := gh.Complete(c); return err })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/cb?code=x&state=y", nil))
	if w.Code != 401 || store.Len() != 0 || len(w.Result().Cookies()) != 0 {
		t.Errorf("%d, %d sessions, cookies %v", w.Code, store.Len(), w.Result().Cookies())
	}
}

// The session of a login in progress lasts as long as the login may take, so
// a crawler on the login page does not fill the store for a day.
func TestTheSessionOfALoginInProgressIsShort(t *testing.T) {
	gh := newPKCEProvider(t).plugin("gh", func(c *oauth2.Config) { c.MaxLoginAge = 7 * time.Minute })
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/login", func(c *aemeath.Ctx) error { return gh.Begin(c) })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	if ck := w.Result().Cookies()[0]; ck.MaxAge != 7*60 {
		t.Errorf("it lasts %d s, want MaxLoginAge", ck.MaxAge)
	}
}
