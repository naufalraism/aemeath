package jwt_test

import (
	"strings"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"

	"github.com/naufalraism/aemeath/jwt"
)

// RFC 7515, section 4.1.11: a token with a critical header parameter that the
// verifier does not understand is refused, not read without it.
func TestCriticalHeadersAreRefused(t *testing.T) {
	secret := strings.Repeat("k", 32)
	v := jwt.NewVerifier(jwt.Config{SecretKey: secret})
	for name, crit := range map[string]any{"none": nil, "unknown": []string{"x"}, "b64": []string{"b64"}, "not a list": "x", "empty": []string{}} {
		tok := gojwt.NewWithClaims(gojwt.SigningMethodHS256, gojwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()})
		if crit != nil {
			tok.Header["crit"] = crit
		}
		s, err := tok.SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.Verify(s); (err == nil) != (crit == nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
