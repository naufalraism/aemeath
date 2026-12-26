package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type line struct {
	ID    int    `path:"id" json:"id" validate:"gt=0"`
	Title string `query:"q" json:"title" validate:"min=2" description:"Shown"`
	Kind  string `form:"kind" validate:"oneof=a b"`
}

type order struct {
	Lines []line `json:"lines"`
}

// A struct with a path tag that is also used inside a body is plain JSON
// there. The Zod schema wanted its id, which the server does not; the server
// let {"id":0} through gt=0 and called the field "q" in its errors.
func TestParameterTagsOnlyCountInTheInput(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/orders", func(_ *aemeath.Ctx, in order) (order, error) { return in, nil })
	aemeath.GET(app, "/lines/{id}", func(_ *aemeath.Ctx, in struct {
		ID int `path:"id" json:"id" validate:"gt=0"`
	}) (int, error) {
		return in.ID, nil
	})
	aemeath.PUT(app, "/lines/{id}", func(_ *aemeath.Ctx, in struct {
		ID int `path:"id" json:"id" validate:"gt=0"`
	}) (int, error) {
		return in.ID, nil
	})

	if code, got := askJSON(t, app, "POST", "/orders", `{"lines":[{}]}`); code != 200 {
		t.Errorf("without an id: %d %s", code, got)
	}
	code, got := askJSON(t, app, "POST", "/orders", `{"lines":[{"id":0,"title":"","Kind":""}]}`)
	if code != 422 {
		t.Errorf("empty values: %d %s", code, got)
	}
	contains(t, "the errors", got, `"field":"lines[0].id"`, `"field":"lines[0].title"`, `"field":"lines[0].Kind"`)
	if _, got := askJSON(t, app, "PUT", "/lines/7", `{"id":9}`); got != "7" {
		t.Errorf("the path parameter of an input: %s", got)
	}

	contains(t, "schemas.ts", app.ZodSchemas(),
		"  id: z.number().int().gt(0).nullable().optional(),\n",
		"  title: z.string().min(2).nullable().optional(),\n",
		"  Kind: z.enum([\"a\", \"b\"]).nullable().optional(),\n",
		"getLinesByIdPathSchema = z.object({\n  id: z.number().int().gt(0),\n")
	contains(t, "client.ts", app.TypeScriptClient(), "/** Shown @minLength 2 */ title?: string | null | undefined;")
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc), `"title":{"description":"Shown","minLength":2,"nullable":true,"type":"string"}`)
}
