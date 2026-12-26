package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type owner struct {
	Name string `json:"name"`
}

type petIn struct {
	Kind  string `json:"kind" validate:"oneof=cat dog"`
	Level int    `json:"level" validate:"oneof=1 2"`
	Must  string `json:"must" validate:"required,oneof=a b"`
}

type petOut struct {
	Owner *owner `json:"owner" description:"Who feeds it"`
}

// Validators refused null where the document says it may be null: an enum has
// to list it, and "nullable" does nothing without a "type" beside it (ajv
// does not even load such a schema).
func TestOpenAPINullIsAllowedByValidators(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/pets", func(*aemeath.Ctx, petIn) (petOut, error) { return petOut{}, nil })
	if _, got := askJSON(t, app, "POST", "/pets", `{"kind":null,"must":"a"}`); got != `{"owner":null}` {
		t.Fatal(got)
	}
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc),
		`"kind":{"enum":["cat","dog",null],"nullable":true,"type":"string"}`,
		`"level":{"enum":[1,2,null],"format":"int64","nullable":true,"type":"integer"}`,
		`"must":{"enum":["a","b"],"type":"string"}`,
		`"owner":{"anyOf":[{"$ref":"#/components/schemas/Owner"},{"enum":[null],"nullable":true,"type":"object"}],"description":"Who feeds it"}`)
}
