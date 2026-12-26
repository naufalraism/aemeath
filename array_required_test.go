package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type route2 struct {
	Ends  [2]streetOf    `json:"ends"`
	Maybe [2]*streetOf   `json:"maybe"`
	Grid  [1][2]streetOf `json:"grid"`
	Plain [2]int         `json:"plain"`
}

// An array always has all its elements, so the server checks the required
// fields in each of them. The generators called such a field optional.
func TestArraysOfStructsWithRequiredFields(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/route", func(*aemeath.Ctx, route2) (bool, error) { return true, nil })
	full := `[{"street":"a"},{"street":"b"}]`
	for body, want := range map[string]int{
		`{}`:                    422,
		`{"ends":` + full + `}`: 422,
		`{"ends":[{"street":"a"}],"grid":[` + full + `]}`: 422,
		`{"ends":` + full + `,"grid":[` + full + `]}`:     200,
	} {
		if code, got := askJSON(t, app, "POST", "/route", body); code != want {
			t.Errorf("%s: %d %s, want %d", body, code, got, want)
		}
	}
	contains(t, "schemas.ts", app.ZodSchemas(),
		"  ends: z.array(z.lazy(() => StreetOfSchema)).min(2),",
		"  maybe: z.array(z.lazy(() => StreetOfSchema)).nullable().optional(),",
		"  grid: z.array(z.array(z.lazy(() => StreetOfSchema)).min(2)).min(1),",
		"  plain: z.array(z.number().int()).nullable().optional(),")
	contains(t, "client.ts", app.TypeScriptClient(), "ends: Array<StreetOf>;", "maybe?: ")
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc), `"ends":{"items":{"$ref":"#/components/schemas/StreetOfInput"},"minItems":2,"type":"array"}`, `"required":["ends","grid"]`)
}
