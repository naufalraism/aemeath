package aemeath_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// Functions of the public API that no other test calls (coverage, 29 Nov).

func TestParamReturnsThePathParameter(t *testing.T) {
	app := aemeath.New()
	app.Handle("GET", "/users/{id}/posts/{slug}", func(c *aemeath.Ctx) error {
		return c.JSON(200, map[string]string{"id": c.Param("id"), "slug": c.Param("slug"), "none": c.Param("none")})
	})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/users/42/posts/hello%20world", nil))
	var got map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got["id"] != "42" || got["slug"] != "hello world" || got["none"] != "" {
		t.Fatalf("Param gave %v", got)
	}
}

func TestAuthenticatedReportsMarkAuthenticated(t *testing.T) {
	app := aemeath.New()
	app.Use(func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			if c.R.Header.Get("X-Test-Login") == "yes" {
				c.MarkAuthenticated()
			}
			return next(c)
		}
	})
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		return c.JSON(200, map[string]bool{"authed": c.Authenticated()})
	})
	for _, login := range []string{"yes", ""} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Test-Login", login)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		want := `{"authed":` + map[string]string{"yes": "true", "": "false"}[login] + "}"
		if strings.TrimSpace(rec.Body.String()) != want {
			t.Errorf("login %q: %s, want %s", login, rec.Body.String(), want)
		}
	}
}

func TestErrorHelpersSendTheirStatusAndMessage(t *testing.T) {
	cases := []struct {
		err  *aemeath.HTTPError
		code int
	}{
		{aemeath.BadRequest("m"), 400},
		{aemeath.Unauthorized("m"), 401},
		{aemeath.Forbidden("m"), 403},
		{aemeath.NotFound("m"), 404},
		{aemeath.MethodNotAllowed("m"), 405},
		{aemeath.Conflict("m"), 409},
		{aemeath.PayloadTooLarge("m"), 413},
		{aemeath.UnsupportedMediaType("m"), 415},
		{aemeath.UnprocessableEntity("m"), 422},
		{aemeath.TooManyRequests("m"), 429},
		{aemeath.InternalError("m"), 500},
	}
	for _, tc := range cases {
		if tc.err.Code != tc.code || tc.err.Error() != "m" {
			t.Errorf("helper for %d gave code %d, Error() %q", tc.code, tc.err.Code, tc.err.Error())
		}
		// Returned from a handler, wrapped or not, it is the response.
		app := aemeath.New()
		e := tc.err
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return errors.Join(e) })
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code != tc.code {
			t.Errorf("handler returning the %d helper answered %d", tc.code, rec.Code)
		}
		if tc.code < 500 && !strings.Contains(rec.Body.String(), `"m"`) {
			t.Errorf("%d: body %s does not carry the message", tc.code, rec.Body.String())
		}
	}
}

func TestPATCHRegistersAPatchRoute(t *testing.T) {
	type In struct {
		ID   int    `path:"id"`
		Name string `json:"name" validate:"required"`
	}
	app := aemeath.New()
	aemeath.PATCH(app, "/items/{id}", func(c *aemeath.Ctx, in In) (In, error) { return in, nil })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PATCH", "/items/7", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"name":"x"`) {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/items/7", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET on a PATCH route: %d, want 405", rec.Code)
	}
	paths := app.OpenAPI(aemeath.Info{Title: "t"})["paths"].(map[string]any)
	if _, ok := paths["/items/{id}"].(map[string]any)["patch"]; !ok {
		t.Error("the OpenAPI document has no patch operation")
	}
}
