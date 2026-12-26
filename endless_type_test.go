package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type menu map[string]menu

type outline []outline

type menuPage struct {
	Menu    menu       `json:"menu"`
	Parts   []*outline `json:"parts"`
	Heading string     `json:"heading" validate:"required"`
}

// A list or map of itself made the server hang at startup, without a word:
// looking for its element type never ended.
func TestTypesMadeOfThemselves(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/menu", func(*aemeath.Ctx, struct{}) (menu, error) {
		return menu{"file": {"open": nil}}, nil
	})
	aemeath.POST(app, "/page", func(_ *aemeath.Ctx, in menuPage) (menuPage, error) { return in, nil })

	if _, got := askJSON(t, app, "GET", "/menu", ""); got != `{"file":{"open":{}}}` {
		t.Errorf("GET /menu: %s", got)
	}
	body := `{"menu":{"a":{"b":{}}},"parts":[[[],[]]],"heading":"x"}`
	if _, got := askJSON(t, app, "POST", "/page", body); got != body {
		t.Errorf("POST /page: %s", got)
	}
	if code, _ := askJSON(t, app, "POST", "/page", `{"menu":{"a":{}}}`); code != 422 {
		t.Errorf("without heading: %d", code)
	}

	contains(t, "client.ts", app.TypeScriptClient(), "getMenu: () =>\n      request<unknown>", "menu: unknown;", "parts: unknown;")
	contains(t, "schemas.ts", app.ZodSchemas(), "menu: z.unknown()")
	if _, err := json.Marshal(app.OpenAPI(aemeath.Info{})); err != nil {
		t.Error(err)
	}
}
