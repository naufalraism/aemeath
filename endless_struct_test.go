package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type tree []struct {
	Name     string `json:"name" validate:"required"`
	Children tree   `json:"children"`
}

type shelf map[string]*struct {
	Boxes [2][]shelf `json:"boxes"`
}

type forest []struct {
	Parts []forest `json:"parts"`
}

type link *struct {
	Value int  `json:"value"`
	Next  link `json:"next"`
}

type kids []kid

type kid struct {
	Name string `json:"name"`
	Kids kids   `json:"kids"`
}

type cut []struct {
	Up   cut    `json:"-"`
	Name string `json:"name"`
}

// A list of structs without a name that holds the list again killed the whole
// server when one of the generators ran, also for GET /openapi.json: a stack
// overflow, which no recover can stop.
func TestListsThatHoldThemselvesInsideAStruct(t *testing.T) {
	type page struct {
		Tree   tree     `json:"tree" validate:"required"`
		Shelf  shelf    `json:"shelf"`
		Kids   kids     `json:"kids"`
		Cut    cut      `json:"cut"`
		Trees  []tree   `json:"trees"`
		Link   link     `json:"link"`
		Forest []forest `json:"forest"`
	}
	app := aemeath.New()
	app.EnableDocs(aemeath.Info{})
	aemeath.POST(app, "/page", func(_ *aemeath.Ctx, in page) (page, error) { return in, nil })

	zod := app.ZodSchemas()
	contains(t, "schemas.ts", zod, "tree: z.unknown()", "shelf: z.unknown()", "kids: z.array(z.lazy(() => KidInSchema))", "trees: z.array(z.unknown())", "link: z.unknown()", "forest: z.array(z.unknown())")
	contains(t, "schemas.ts", zod, "cut: z.array(z.object({ name: z.string()")
	contains(t, "client.ts", app.TypeScriptClient(), "tree: unknown", "shelf: unknown", "trees: Array<unknown>", "cut: Array<{ name: string }>")
	if code, doc := askJSON(t, app, "GET", "/openapi.json", ""); code != 200 || !json.Valid([]byte(doc)) {
		t.Errorf("/openapi.json: %d %s", code, doc)
	}

	// The server itself checks every level.
	const body = `{"tree":[{"name":"a","children":[{"name":"b","children":[]}]}]}`
	if code, got := askJSON(t, app, "POST", "/page", body); code != 200 {
		t.Errorf("a tree: %d %s", code, got)
	}
	code, got := askJSON(t, app, "POST", "/page", `{"tree":[{"name":"a","children":[{"children":[]}]}]}`)
	if code != 422 {
		t.Errorf("a branch without a name: %d %s", code, got)
	}
	contains(t, "422", got, `"field":"tree[0].children[0].name"`)
}
