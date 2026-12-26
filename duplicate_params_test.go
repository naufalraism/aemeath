package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

// Two fields for one parameter made client.ts, schemas.ts and openapi.json
// name it twice, so the TypeScript did not compile.
func TestOneFieldPerParameter(t *testing.T) {
	type query struct {
		A string `query:"x"`
		B string `query:"x"`
	}
	type header struct {
		A string `header:"X-Trace"`
		B string `header:"x-trace"`
	}
	type form struct {
		A string `form:"x"`
		B int    `form:"x"`
	}
	type fine struct {
		A string `query:"x"`
		B string `header:"x"`
		C string `query:"X"`
	}
	app := aemeath.New()
	contains(t, "query", panicText(func() { aemeath.GET(app, "/q", func(*aemeath.Ctx, query) (int, error) { return 0, nil }) }), `fields A and B of query are both filled from the query value "x"`)
	contains(t, "header", panicText(func() { aemeath.GET(app, "/h", func(*aemeath.Ctx, header) (int, error) { return 0, nil }) }), `fields A and B of header`)
	contains(t, "form", panicText(func() { aemeath.POST(app, "/f", func(*aemeath.Ctx, form) (int, error) { return 0, nil }) }), `fields A and B of form`)
	if msg := panicText(func() { aemeath.GET(app, "/ok", func(*aemeath.Ctx, fine) (int, error) { return 0, nil }) }); msg != "" {
		t.Error(msg)
	}
}
