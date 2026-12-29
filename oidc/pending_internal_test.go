package oidc

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// What Complete says about a login that is not whole, too old, or not ours,
// before it talks to the provider.
func TestLoginsThatCannotBeCompleted(t *testing.T) {
	p := &Provider{cfg: Config{ClientID: "me", MaxLoginAge: 10 * time.Minute}}
	now := time.Now()
	login := func(s, n, v string, at time.Time) map[string]any {
		return map[string]any{"s": s, "n": n, "v": v, "t": float64(at.Unix())}
	}
	for name, c := range map[string]struct {
		stored any
		query  string
		want   string
	}{
		"none":           {nil, "state=s&code=c", "no login in progress"},
		"no state":       {login("", "n", "v", now), "state=&code=c", "no login in progress"},
		"no nonce":       {login("s", "", "v", now), "state=s&code=c", "no login in progress"},
		"no verifier":    {login("s", "n", "", now), "state=s&code=c", "no login in progress"},
		"other text":     {"s", "state=s&code=c", "no login in progress"},
		"too old":        {login("s", "n", "v", now.Add(-11*time.Minute)), "state=s&code=c", "took too long"},
		"too old, int64": {map[string]any{"s": "s", "n": "n", "v": "v", "t": now.Add(-11 * time.Minute).Unix()}, "state=s&code=c", "took too long"},
		"int64":          {map[string]any{"s": "s", "n": "n", "v": "v", "t": now.Unix()}, "state=x&code=c", "state mismatch"},
		"young enough":   {login("s", "n", "v", now.Add(-9*time.Minute)), "state=x&code=c", "state mismatch"},
		"no state sent":  {login("s", "n", "v", now), "code=c", "state mismatch"},
		"no code":        {login("s", "n", "v", now), "state=s", "missing code"},
		"refused":        {login("s", "n", "v", now), "error=access_denied%0Aline&state=s", "(access_denied?line)"},
	} {
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
		app.Handle("GET", "/cb", func(c2 *aemeath.Ctx) error {
			s := session.From(c2)
			if c.stored != nil {
				s.Set(sessionKey, c.stored)
			}
			_, err := p.Complete(c2)
			if _, left := s.Get(sessionKey); left {
				t.Errorf("%s: the login can be tried again", name)
			}
			return err
		})
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/cb?"+c.query, nil))
		if w.Code != 401 || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s, want %s", name, w.Code, w.Body, c.want)
		}
	}
}

func TestIdentityOfClaims(t *testing.T) {
	p := &Provider{cfg: Config{ClientID: "me", Issuer: "iss"}}
	for name, c := range map[string]struct {
		claims gojwt.MapClaims
		want   string // the error, or "" for none
	}{
		"plain":              {gojwt.MapClaims{"nonce": "n", "sub": "7", "aud": "me", "email": "a@b.c", "name": "Ann", "email_verified": true}, ""},
		"verified as text":   {gojwt.MapClaims{"nonce": "n", "sub": "7", "email": "a@b.c", "name": "Ann", "email_verified": "true"}, ""},
		"one audience":       {gojwt.MapClaims{"nonce": "n", "sub": "7", "aud": []any{"me"}, "email": "a@b.c", "name": "Ann", "email_verified": true}, ""},
		"two, ours":          {gojwt.MapClaims{"nonce": "n", "sub": "7", "aud": []any{"me", "x"}, "azp": "me", "email": "a@b.c", "name": "Ann", "email_verified": true}, ""},
		"two, not ours":      {gojwt.MapClaims{"nonce": "n", "sub": "7", "aud": []any{"me", "x"}, "azp": "x"}, "azp is not this client"},
		"two, without azp":   {gojwt.MapClaims{"nonce": "n", "sub": "7", "aud": []any{"me", "x"}}, "azp is not this client"},
		"no subject":         {gojwt.MapClaims{"nonce": "n"}, "no subject"},
		"a subject of 7":     {gojwt.MapClaims{"nonce": "n", "sub": 7.0}, "no subject"},
		"no nonce":           {gojwt.MapClaims{"sub": "7"}, "nonce mismatch"},
		"the nonce of other": {gojwt.MapClaims{"nonce": "m", "sub": "7"}, "nonce mismatch"},
	} {
		id, err := p.identity(c.claims, "n", nil)
		if c.want == "" {
			if err != nil || id.Subject != "7" || id.Issuer != "iss" || id.Email != "a@b.c" || id.Name != "Ann" || !id.EmailVerified {
				t.Errorf("%s: %+v %v", name, id, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	for claim, want := range map[any]bool{true: true, false: false, "true": true, "false": false, "": false, 1.0: false, nil: false} {
		id, err := p.identity(gojwt.MapClaims{"nonce": "n", "sub": "7", "email_verified": claim}, "n", nil)
		if err != nil || id.EmailVerified != want {
			t.Errorf("email_verified %v: %v %v", claim, id, err)
		}
	}
	for in, want := range map[string]string{strings.Repeat("a", 65): strings.Repeat("a", 64), strings.Repeat("a", 64): strings.Repeat("a", 64), "a b~\x1f\x7f\n": "a b~???", "é": "?"} {
		if got := sanitize(in); got != want {
			t.Errorf("sanitize(%q) = %q", in, got)
		}
	}
}
