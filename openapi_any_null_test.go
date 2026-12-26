package aemeath_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// An optional field of any type was {"nullable": true}, and ajv does not load
// a schema that has "nullable" without a "type".
func TestOpenAPIAnyValueIsNotNullable(t *testing.T) {
	type in struct {
		Meta any             `json:"meta" description:"Anything"`
		Raw  json.RawMessage `json:"raw"`
		Name *string         `json:"name"`
	}
	app := aemeath.New()
	aemeath.POST(app, "/any", func(_ *aemeath.Ctx, v in) (in, error) { return v, nil })
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc), `"meta":{"description":"Anything"}`, `"raw":{}`, `"name":{"nullable":true,"type":"string"}`)
	if strings.Contains(string(doc), `{"nullable":true}`) {
		t.Errorf("nullable without a type:\n%s", doc)
	}
}
