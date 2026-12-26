package oidc_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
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

// Why a login failed at the provider was not logged anywhere.
func TestFailedLoginIsLogged(t *testing.T) {
	for name, tc := range map[string]struct {
		breakIt func(*fakeIdP)
		want    string
	}{
		"code exchange": {func(f *fakeIdP) { f.challenge = "another" }, "invalid_grant"},
		"id token":      {func(f *fakeIdP) { f.tamper = func(c map[string]any) { c["aud"] = "another-app" } }, "invalid audience"},
	} {
		f := newIdP(t)
		app, _ := f.app(t)
		var log bytes.Buffer
		app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
		ck, state := f.login(t, app)
		f.mu.Lock()
		tc.breakIt(f)
		f.mu.Unlock()
		w := callback(app, ck, "code=abc&state="+state)
		if w.Code != 401 || strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s: %d %s, want a 401 without the cause", name, w.Code, w.Body)
		}
		if !strings.Contains(log.String(), tc.want) || !strings.Contains(log.String(), f.srv.URL) {
			t.Errorf("%s: the log lacks %q or the issuer: %s", name, tc.want, log.String())
		}
	}
}
