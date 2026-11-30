package jwt_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/jwt"
)

// Issue signs a token for a user; Middleware checks it on every request of
// the group and UserID reads the subject. A request without a valid token
// is a 401 before the handler runs.
func ExampleMiddleware() {
	const secret = "at-least-32-bytes-of-random-secret!!"
	token, err := jwt.Issue("HS256", []byte(secret), jwt.IssueOptions{Subject: "user-42", TTL: time.Hour})
	if err != nil {
		panic(err)
	}

	app := aemeath.New()
	api := app.Group("/api", jwt.Middleware(jwt.Config{SecretKey: secret}))
	aemeath.GET(api, "/me", func(c *aemeath.Ctx, _ struct{}) (string, error) {
		return jwt.UserID(c), nil
	})

	for _, auth := range []string{"Bearer " + token, ""} {
		req := httptest.NewRequest("GET", "/api/me", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		fmt.Println(rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	// Output:
	// 200 "user-42"
	// 401 {"error":"missing token or invalid Authorization format"}
}
