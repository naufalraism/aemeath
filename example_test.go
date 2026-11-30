package aemeath_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/naufalraism/aemeath"
)

// These examples show on pkg.go.dev and run with go test: each one
// sends requests to the app in-process and prints what came back, so the
// printed output below it is checked on every run.

// send serves one request and prints the status and the body.
func send(app *aemeath.App, method, target, body string) {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	fmt.Println(rec.Code, strings.TrimSpace(rec.Body.String()))
}

// discardLogger keeps the logged 500 out of the printed output.
func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type CreateUserIn struct {
	Name  string `json:"name" validate:"required,max=50"`
	Email string `json:"email" validate:"required,email"`
}

type User struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// One struct describes the request: where each field comes from and its
// rules. The handler only runs with valid input; otherwise the client gets
// a 422 naming every field that failed.
func Example() {
	app := aemeath.New()
	aemeath.POST(app, "/users", func(c *aemeath.Ctx, in CreateUserIn) (User, error) {
		return User{ID: 1, Name: in.Name, Email: in.Email}, nil
	}, aemeath.Status(http.StatusCreated))

	send(app, "POST", "/users", `{"name":"Ana","email":"ana@example.com"}`)
	send(app, "POST", "/users", `{"name":"","email":"not-an-email"}`)
	// Output:
	// 201 {"id":1,"name":"Ana","email":"ana@example.com"}
	// 422 {"error":"validation failed","errors":[{"field":"name","rule":"required","message":"is required"},{"field":"email","rule":"email","message":"must be a valid email address"}]}
}

type GetUserIn struct {
	ID     int    `path:"id"`
	Fields string `query:"fields"`
}

// Path parameters, the query string and headers bind into the same struct
// as the body, by tag. A value of the wrong type is a 400 naming the
// parameter; the handler does not run.
func ExampleGET() {
	app := aemeath.New()
	aemeath.GET(app, "/users/{id}", func(c *aemeath.Ctx, in GetUserIn) (map[string]any, error) {
		return map[string]any{"id": in.ID, "fields": in.Fields}, nil
	})

	send(app, "GET", "/users/7?fields=name", "")
	send(app, "GET", "/users/seven", "")
	// Output:
	// 200 {"fields":"name","id":7}
	// 400 {"error":"invalid value for path parameter 'id'"}
}

// Return an *HTTPError for an answer other than 500; NotFound, Conflict,
// Forbidden and the others set the status. Any other error is a 500 whose
// message the client never sees (it is logged instead).
func ExampleNotFound() {
	app := aemeath.New()
	app.SetLogger(discardLogger())
	aemeath.GET(app, "/users/{id}", func(c *aemeath.Ctx, in GetUserIn) (User, error) {
		if in.ID == 1 {
			return User{}, errors.New("database is down")
		}
		return User{}, aemeath.NotFound("no user with that id")
	})

	send(app, "GET", "/users/2", "")
	send(app, "GET", "/users/1", "")
	// Output:
	// 404 {"error":"no user with that id"}
	// 500 {"error":"internal server error"}
}

// A group shares a path prefix and middleware. The routes are registered
// with the group instead of the app.
func ExampleApp_Group() {
	app := aemeath.New()
	requireKey := func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			if c.R.Header.Get("X-Key") != "secret" {
				return aemeath.Unauthorized("missing key")
			}
			return next(c)
		}
	}
	admin := app.Group("/admin", requireKey)
	aemeath.GET(admin, "/stats", func(c *aemeath.Ctx, _ struct{}) (map[string]int, error) {
		return map[string]int{"users": 3}, nil
	})

	send(app, "GET", "/admin/stats", "")
	req := httptest.NewRequest("GET", "/admin/stats", nil)
	req.Header.Set("X-Key", "secret")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	fmt.Println(rec.Code, strings.TrimSpace(rec.Body.String()))
	// Output:
	// 401 {"error":"missing key"}
	// 200 {"users":3}
}

type Greeter struct{ Greeting string }

// Provide puts a shared value (a database, a client, a config) into the
// app; handlers read it with Get or MustGet, by type.
func ExampleProvide() {
	app := aemeath.New()
	aemeath.Provide(app, &Greeter{Greeting: "Hello"})
	aemeath.GET(app, "/hello", func(c *aemeath.Ctx, _ struct{}) (string, error) {
		return aemeath.MustGet[*Greeter](c).Greeting + ", world", nil
	})

	send(app, "GET", "/hello", "")
	// Output:
	// 200 "Hello, world"
}

// RateLimiter allows each client a number of requests per window, here
// two per minute, then answers 429 with Retry-After.
func ExampleRateLimiter() {
	app := aemeath.New()
	app.Use(aemeath.RateLimiter(2, time.Minute))
	aemeath.GET(app, "/", func(c *aemeath.Ctx, _ struct{}) (string, error) { return "ok", nil })

	for range 3 {
		send(app, "GET", "/", "")
	}
	// Output:
	// 200 "ok"
	// 200 "ok"
	// 429 {"error":"too many requests, please try again later"}
}

// Every route is also an Endpoint: the typed client calls it with the same
// In and Out types, so a changed field is a compile error, not a runtime
// surprise. Here the client talks to a test server.
func ExampleEndpoint_Call() {
	app := aemeath.New()
	createUser := aemeath.POST(app, "/users", func(c *aemeath.Ctx, in CreateUserIn) (User, error) {
		return User{ID: 1, Name: in.Name, Email: in.Email}, nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()

	client := aemeath.NewClient(srv.URL)
	user, err := createUser.Call(context.Background(), client, CreateUserIn{Name: "Ana", Email: "ana@example.com"})
	fmt.Println(user, err)

	_, err = createUser.Call(context.Background(), client, CreateUserIn{Name: "Ana"})
	var he *aemeath.HTTPError
	if errors.As(err, &he) {
		fmt.Println(he.Code, he.Message)
	}
	// Output:
	// {1 Ana ana@example.com} <nil>
	// 422 validation failed
}
