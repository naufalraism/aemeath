package aemeath_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
)

type plainByte uint8

type shades struct {
	Shades []shade     `json:"shades" validate:"max=2"`
	Bytes  []byte      `json:"bytes"`
	Plain  []plainByte `json:"plain"`
}

type shadeQuery struct {
	Shades []shade `query:"shade"`
}

// encoding/json writes []byte as base64, but a list of a byte type with
// MarshalText as a list of names. The generators called that a string too, so
// the Zod schema refused what the server sends and reads.
func TestListsOfByteEnums(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/shades", func(_ *aemeath.Ctx, in shades) (shades, error) { return in, nil })
	list := aemeath.GET(app, "/shades", func(_ *aemeath.Ctx, in shadeQuery) ([]shade, error) { return in.Shades, nil })

	body := `{"shades":["red","green"],"bytes":"AQI=","plain":"AQI="}`
	if _, got := askJSON(t, app, "POST", "/shades", body); got != body {
		t.Errorf("POST: %s", got)
	}
	contains(t, "client.ts", app.TypeScriptClient(), "  shades: Array<string>;", "  bytes: string;", "  plain: string;", "request<Array<string>>")
	contains(t, "schemas.ts", app.ZodSchemas(), "  shades: z.array(z.string()).max(2).nullable().optional(),", "  plain: z.string()")
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc), `"shades":{"items":{"type":"string"},"maxItems":2,`)

	// A query parameter of them is repeated, like any other list.
	srv := httptest.NewServer(app)
	defer srv.Close()
	got, err := list.Call(context.Background(), aemeath.NewClient(srv.URL), shadeQuery{Shades: []shade{2, 1}})
	if err != nil || len(got) != 2 || got[0] != 2 || got[1] != 1 {
		t.Errorf("GET: %v, %v", got, err)
	}
}
