package oidc_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oidc"
	"github.com/naufalraism/aemeath/session"
)

// A callback without a login in progress has nothing to store. It made a
// session of 24 hours for every request.
func TestACallbackWithoutALoginStoresNothing(t *testing.T) {
	f := newIdP(t)
	p, err := oidc.Discover(t.Context(), oidc.Config{Issuer: f.srv.URL, ClientID: clientID, ClientSecret: "s", RedirectURL: "http://localhost/cb"})
	if err != nil {
		t.Fatal(err)
	}
	store := session.NewMemoryStore()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("GET", "/cb", func(c *aemeath.Ctx) error { _, err := p.Complete(c); return err })
	w := callback(app, nil, "code=x&state=y")
	if w.Code != 401 || store.Len() != 0 || len(w.Result().Cookies()) != 0 {
		t.Errorf("%d, %d sessions, cookies %v", w.Code, store.Len(), w.Result().Cookies())
	}
}
