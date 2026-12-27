package jwt_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jwt"
)

// Every curve of ES256, ES384 and ES512 can be read from a key set, and a
// token without a kid finds the only key.
func TestEveryCurveOfAKeySet(t *testing.T) {
	for alg, c := range map[string]struct {
		curve elliptic.Curve
		name  string
	}{"ES256": {elliptic.P256(), "P-256"}, "ES384": {elliptic.P384(), "P-384"}, "ES512": {elliptic.P521(), "P-521"}} {
		key, err := ecdsa.GenerateKey(c.curve, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		jwk := ecJWK("k", &key.PublicKey)
		jwk["crv"] = c.name
		set, err := jwt.NewJWKS(newProvider(t, jwk).srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		for _, kid := range []string{"k", ""} {
			token, err := jwt.Issue(alg, key, jwt.IssueOptions{Subject: "7", TTL: time.Minute, KeyID: kid})
			if err != nil {
				t.Fatal(err)
			}
			if claims, err := jwt.NewVerifier(jwt.Config{JWKS: set}).Verify(token); err != nil || claims["sub"] != "7" {
				t.Errorf("%s, kid %q: %v %v", alg, kid, claims, err)
			}
			if _, _, err := set.Key(t.Context(), kid); err != nil {
				t.Errorf("%s: Key(%q): %v", alg, kid, err)
			}
		}
	}
}
