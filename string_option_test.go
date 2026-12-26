package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type quotedText struct {
	Name string `json:"name,string"`
}

type quotedNumber struct {
	Price json.Number `json:"price,string"`
}

// The string option on text means "\"x\"" in JSON. client.ts said string, so
// a frontend sent "x" and got a 400.
func TestStringOptionOnTextIsRefused(t *testing.T) {
	app := aemeath.New()
	msg := panicText(func() {
		aemeath.POST(app, "/n", func(_ *aemeath.Ctx, in struct {
			Inner []quotedText `json:"inner"`
		}) (int, error) {
			return 0, nil
		})
	})
	contains(t, "the panic", msg, `quotedText.Name: the string option`, `"\"x\""`)

	// A json.Number is a number, which the option writes as text.
	aemeath.POST(app, "/p", func(_ *aemeath.Ctx, in quotedNumber) (quotedNumber, error) { return in, nil })
	if _, got := askJSON(t, app, "POST", "/p", `{"price":"1.5"}`); got != `{"price":"1.5"}` {
		t.Error(got)
	}
	contains(t, "client.ts", app.TypeScriptClient(), "  price: string;")
	contains(t, "schemas.ts", app.ZodSchemas(), `  price: z.string().regex(/^-?\d+(\.\d+)?([eE][-+]?\d+)?$/),`)
}
