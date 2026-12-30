package aemeath_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
)

type found struct {
	ID int `json:"id"`
}

// A handler that returns a nil pointer answers null, which client.ts said
// could not happen: the frontend crashed on the first field it read.
func TestANilPointerAnswerIsNullInTheClient(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/maybe", func(*aemeath.Ctx, struct{}) (*found, error) { return nil, nil })
	aemeath.GET(app, "/always", func(*aemeath.Ctx, struct{}) (found, error) { return found{}, nil })
	if _, got := askJSON(t, app, "GET", "/maybe", ""); got != "null" {
		t.Errorf("GET /maybe: %s", got)
	}
	contains(t, "client.ts", app.TypeScriptClient(), "request<Found | null>(opts, \"GET\", \"/maybe\"", "request<Found>(opts, \"GET\", \"/always\"")
}

// A handler that returns nil as an any answered 200 application/json with no
// body at all, which no JSON reader accepts. A nil pointer was always null.
func TestANilAnswerIsNull(t *testing.T) {
	app := aemeath.New()
	ep := aemeath.GET(app, "/any", func(c *aemeath.Ctx, _ struct{}) (any, error) { return nil, nil })
	aemeath.GET(app, "/pointer", func(c *aemeath.Ctx, _ struct{}) (*struct{ A int }, error) { return nil, nil })
	app.Handle("GET", "/json", func(c *aemeath.Ctx) error { return c.JSON(201, nil) })
	app.Handle("GET", "/none", func(c *aemeath.Ctx) error { return c.JSON(204, nil) })
	for path, want := range map[string]string{"/any": "200 null\n", "/pointer": "200 null\n", "/json": "201 null\n", "/none": "204 "} {
		w := do(app, "GET", path, "")
		if got := fmt.Sprintf("%d %s", w.Code, w.Body); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
		if ct := w.Header().Get("Content-Type"); w.Code != 204 && ct != "application/json" {
			t.Errorf("%s: Content-Type %q", path, ct)
		}
	}
	srv := httptest.NewServer(app)
	defer srv.Close()
	if out, err := ep.Call(context.Background(), aemeath.NewClient(srv.URL), struct{}{}); out != nil || err != nil {
		t.Errorf("the client got %v, %v", out, err)
	}
}
