package jwt_test

import (
	"errors"
	"testing"

	"github.com/naufalraism/aemeath/jwt"
)

// Keys published without a kid, or with the same one, replaced each other:
// tokens signed with any but the last were refused.
func TestKeysThatShareAKidAllWork(t *testing.T) {
	testKeys(t)
	for _, kid := range []string{"", "same"} {
		p := newProvider(t,
			rsaJWK(kid, &rsaKey.PublicKey, nil), rsaJWK(kid, &rsaKey2.PublicKey, nil),
			ecJWK(kid, &ecKey.PublicKey), rsaJWK("other", &weakRSA.PublicKey, nil))
		app := build(jwt.Config{JWKSURL: p.srv.URL})
		for i, tok := range []string{issue(t, "RS256", rsaKey, kid), issue(t, "RS256", rsaKey2, kid), issue(t, "ES256", ecKey, kid)} {
			if got := status(app, tok); got != 200 {
				t.Errorf("kid %q: a token of key %d gets %d", kid, i+1, got)
			}
		}
		if got := status(app, issue(t, "EdDSA", edKey, kid)); got != 401 {
			t.Errorf("kid %q: a token of a key that is not published gets %d", kid, got)
		}
		set, err := jwt.NewJWKS(p.srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := set.Key(t.Context(), kid); errors.Is(err, jwt.ErrKeyNotFound) != (kid == "") {
			t.Errorf("Key(%q): %v", kid, err)
		}
	}
	// With several keys that have an id, a token must say which.
	p := newProvider(t, rsaJWK("a", &rsaKey.PublicKey, nil), rsaJWK("b", &rsaKey2.PublicKey, nil))
	if got := status(build(jwt.Config{JWKSURL: p.srv.URL}), issue(t, "RS256", rsaKey, "")); got != 401 {
		t.Errorf("a token without a kid gets %d", got)
	}
}

// Each key keeps its own algorithm.
func TestSharedKidKeepsTheAlgorithm(t *testing.T) {
	testKeys(t)
	p := newProvider(t,
		rsaJWK("k", &rsaKey.PublicKey, map[string]any{"alg": "RS512"}), rsaJWK("k", &rsaKey2.PublicKey, map[string]any{"alg": "RS256"}))
	app := build(jwt.Config{JWKSURL: p.srv.URL})
	for _, c := range []struct {
		tok  string
		want int
	}{{issue(t, "RS512", rsaKey, "k"), 200}, {issue(t, "RS256", rsaKey2, "k"), 200}, {issue(t, "RS256", rsaKey, "k"), 401}, {issue(t, "RS384", rsaKey, "k"), 401}} {
		if got := status(app, c.tok); got != c.want {
			t.Errorf("got %d, want %d", got, c.want)
		}
	}
}
