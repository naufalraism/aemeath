package jwt_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/jwt"
)

// A numeric "sub" or id over 2^53 was read as another number, and with it as
// another user.
func TestLargeNumericIDsAreExact(t *testing.T) {
	cfg := jwt.Config{SecretKey: strings.Repeat("k", 32)}
	app := aemeath.New()
	app.Use(jwt.Middleware(cfg))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		claims, _ := jwt.Claims(c)
		return c.JSON(200, []any{jwt.UserID(c), claims["n"], claims["small"].(float64)})
	})
	for sub, want := range map[any]string{
		int64(1234567890123456789):  "1234567890123456789",
		int64(1234567890123456790):  "1234567890123456790",
		uint64(9999999999999999999): "9999999999999999999",
		42:                          "42",
		"abc":                       "abc",
	} {
		tok, err := jwt.Issue("HS256", []byte(cfg.SecretKey), jwt.IssueOptions{TTL: time.Hour, Claims: map[string]any{"sub": sub, "n": int64(9007199254740993), "small": 1}})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if got := strings.TrimSpace(w.Body.String()); got != `["`+want+`",9007199254740993,1]` {
			t.Errorf("sub %v: %d %s", sub, w.Code, got)
		}
		claims, err := jwt.NewVerifier(cfg).Verify(tok)
		if err != nil || claims["n"] != int64(9007199254740993) {
			t.Errorf("Verify: n is %v (%T), %v", claims["n"], claims["n"], err)
		}
	}
}
