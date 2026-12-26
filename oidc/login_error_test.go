package oidc_test

import (
	"errors"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/oidc"
)

// errors.Is(err, ErrLogin) was always false: Complete only put its text in
// the message, so an app could not send the visitor back to the login page.
func TestErrLoginIsRecognized(t *testing.T) {
	f := newIdP(t)
	app, _ := f.app(t)
	var got error
	app.OnError(func(c *aemeath.Ctx, err error) { got = err; c.W.WriteHeader(aemeath.AsHTTPError(err).Code) })
	ck, _ := f.login(t, app)
	if w := callback(app, ck, "code=abc&state=forged"); w.Code != 401 || !errors.Is(got, oidc.ErrLogin) {
		t.Errorf("%d, errors.Is(%v, ErrLogin) = %v, want a 401 that is ErrLogin", w.Code, got, errors.Is(got, oidc.ErrLogin))
	}
}
