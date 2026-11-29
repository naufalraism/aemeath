package aemeath_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// An operationId must be unique in an OpenAPI document; client generators
// (openapi-generator for Flutter, Kotlin, Swift) name a method after it, and
// two operations with the same id either fail or overwrite each other. Two
// routes can end up with the same id: an explicit OperationID used twice, or
// two paths that give the same generated id. The first route keeps its id and
// the next ones get a number, as in client.ts.
func TestOperationIDsAreUniqueInTheOpenAPIDocument(t *testing.T) {
	app := aemeath.New()
	h := func(c *aemeath.Ctx, _ struct{}) (struct{}, error) { return struct{}{}, nil }
	aemeath.GET(app, "/a", h, aemeath.OperationID("list"))
	aemeath.GET(app, "/b", h, aemeath.OperationID("list"))
	aemeath.GET(app, "/users/{id}", h)
	aemeath.GET(app, "/users/by-id", h)

	ids := map[string]string{}
	for path, item := range app.OpenAPI(aemeath.Info{Title: "t"})["paths"].(map[string]any) {
		for method, op := range item.(map[string]any) {
			ids[strings.ToUpper(method)+" "+path] = op.(map[string]any)["operationId"].(string)
		}
	}
	want := map[string]string{
		"GET /a":           "list",
		"GET /b":           "list2",
		"GET /users/{id}":  "getUsersById",
		"GET /users/by-id": "getUsersById2",
	}
	for k, w := range want {
		if ids[k] != w {
			t.Errorf("%s: operationId %q, want %q", k, ids[k], w)
		}
	}

	// The same names as the functions of client.ts.
	ts := app.TypeScriptClient()
	for _, w := range want {
		if !strings.Contains(ts, w+": (") {
			t.Errorf("client.ts has no function %s", w)
		}
	}
	if t.Failed() {
		t.Logf("operationIds %v", ids)
	}
}
