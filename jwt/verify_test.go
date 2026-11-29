package jwt_test

import (
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"

	"github.com/naufalraism/aemeath/jwt"
)

// Verify checks a token outside a request (a WebSocket handshake, a job)
// with the same rules as the middleware.
func TestVerifyChecksSignatureAndExpiry(t *testing.T) {
	const secret = "a-secret-of-at-least-32-bytes-long!!"
	v := jwt.NewVerifier(jwt.Config{SecretKey: secret})

	good := sign(t, secret, gojwt.MapClaims{"sub": "42", "exp": time.Now().Add(time.Hour).Unix()}, gojwt.SigningMethodHS256)
	claims, err := v.Verify(good)
	if err != nil || claims["sub"] != "42" {
		t.Fatalf("Verify(valid token) = %v, %v", claims, err)
	}

	for name, tok := range map[string]string{
		"wrong secret": sign(t, "another-secret-of-at-least-32-bytes!", gojwt.MapClaims{"sub": "42", "exp": time.Now().Add(time.Hour).Unix()}, gojwt.SigningMethodHS256),
		"expired":      sign(t, secret, gojwt.MapClaims{"sub": "42", "exp": time.Now().Add(-time.Hour).Unix()}, gojwt.SigningMethodHS256),
		"no expiry":    sign(t, secret, gojwt.MapClaims{"sub": "42"}, gojwt.SigningMethodHS256),
		"garbage":      "not.a.token",
	} {
		if c, err := v.Verify(tok); err == nil {
			t.Errorf("%s: Verify accepted it, claims %v", name, c)
		}
	}
}
