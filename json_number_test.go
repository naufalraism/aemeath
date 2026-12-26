package aemeath_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type price struct {
	Amount  json.Number   `json:"amount" validate:"required" example:"12.50"`
	History []json.Number `json:"history"`
	Code    json.Number   `json:"code" validate:"max=5"` // 5 digits
}

// json.Number is a string in Go and a number in JSON. The generators said
// string, so the Zod schema refused every value the server sends.
func TestJSONNumberIsANumber(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/price", func(_ *aemeath.Ctx, in price) (price, error) { return in, nil })

	body := `{"amount":12.50,"history":[1,2e3],"code":7}`
	if _, got := askJSON(t, app, "POST", "/price", body); got != body {
		t.Errorf("POST: %s", got)
	}
	contains(t, "client.ts", app.TypeScriptClient(), "body: { /** @example 12.50 */ amount: number; ", "  history: Array<number>;")
	contains(t, "schemas.ts", app.ZodSchemas(), "  history: z.array(z.number())")
	if zod := app.ZodSchemas(); strings.Contains(zod, "z.number().min(") || strings.Contains(zod, "z.number().max(") {
		t.Errorf("a rule on the digits became one on the number:\n%s", zod)
	}
	doc, err := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, "openapi.json", string(doc), `"amount":{"example":12.50,"type":"number"}`)

	type bad struct {
		N json.Number `json:"n" example:"many"`
	}
	if msg := panicText(func() {
		aemeath.GET(app, "/bad", func(*aemeath.Ctx, struct{}) (bad, error) { return bad{}, nil })
	}); msg == "" {
		t.Error(`example:"many" is not a number, but was accepted`)
	}
}
