package aemeath_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type routerIn struct {
	ID   int    `path:"id" json:"-"`
	Name string `json:"name"`
}

type routerOut struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	By   string `json:"by"`
}

// GET, POST, Route and Register take a Group as well as an App: the path is
// relative to the group's prefix, and the group's middleware and options
// apply, in the responses, the OpenAPI document and the TypeScript client.
func TestRouteFunctionsAcceptAGroup(t *testing.T) {
	app := aemeath.New()
	g := app.Group("/api", func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			c.W.Header().Set("X-Group", "yes")
			return next(c)
		}
	})
	g.Options(aemeath.Tags("items"))
	v1 := g.Group("/v1")
	h := func(c *aemeath.Ctx, in routerIn) (routerOut, error) {
		return routerOut{in.ID, in.Name, c.R.Method}, nil
	}
	aemeath.GET(v1, "/items/{id}", h)
	aemeath.POST(v1, "/items/{id}", h, aemeath.Status(201))
	aemeath.PUT(v1, "/items/{id}", h)
	aemeath.DELETE(v1, "/items/{id}", h)
	aemeath.Route(v1, "OPTIONS", "/items/{id}", h)
	aemeath.Register(v1, aemeath.Endpoint[routerIn, routerOut]{Method: "PATCH", Path: "/items/{id}"}, h)

	for _, m := range []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"} {
		req := httptest.NewRequest(m, "/api/v1/items/7", strings.NewReader(`{"name":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		want := http.StatusOK
		if m == "POST" {
			want = http.StatusCreated
		}
		body := `{"id":7,"name":"x","by":"` + m + `"}`
		if m == "GET" || m == "DELETE" || m == "OPTIONS" {
			body = `{"id":7,"name":"","by":"` + m + `"}` // no body is read for these
		}
		if rec.Code != want || rec.Header().Get("X-Group") != "yes" || strings.TrimSpace(rec.Body.String()) != body {
			t.Errorf("%s /api/v1/items/7: %d X-Group=%q %s, want %d X-Group=yes %s", m, rec.Code, rec.Header().Get("X-Group"), rec.Body, want, body)
		}
	}

	n, _ := json.Marshal(app.OpenAPI(aemeath.Info{Title: "t", Version: "1"}))
	var doc struct {
		Paths map[string]map[string]struct {
			Tags      []string                   `json:"tags"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(n, &doc); err != nil {
		t.Fatal(err)
	}
	ops := doc.Paths["/api/v1/items/{id}"]
	for _, m := range []string{"get", "post", "put", "delete", "patch"} {
		op, ok := ops[m]
		if !ok {
			t.Errorf("OpenAPI has no %s /api/v1/items/{id}: %s", m, n)
			continue
		}
		if strings.Join(op.Tags, ",") != "items" {
			t.Errorf("%s: tags = %v, want the group's [items]", m, op.Tags)
		}
	}
	if _, ok := ops["post"].Responses["201"]; !ok {
		t.Errorf("post: the route's Status(201) option is missing: %v", ops["post"].Responses)
	}
	if ts := app.TypeScriptClient(); !strings.Contains(ts, "/api/v1/items/") {
		t.Errorf("the TypeScript client has no /api/v1/items/ path:\n%s", ts)
	}
}

// An App works through the same functions, as before.
func TestRouteFunctionsStillAcceptAnApp(t *testing.T) {
	app := aemeath.New()
	ep := aemeath.GET(app, "/ping", func(*aemeath.Ctx, struct{}) (string, error) { return "pong", nil })
	if ep.Path != "/ping" || ep.Method != "GET" {
		t.Fatalf("endpoint = %+v", ep)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/ping", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}
