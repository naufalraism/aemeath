package oauth2_test

import (
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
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
