package aemeath_test

import (
	"encoding/json"
	"net"
	"testing"

	"github.com/naufalraism/aemeath"
)

type shade uint8

func (s shade) MarshalText() ([]byte, error) { return []byte([]string{"", "red", "green"}[s]), nil }
func (s *shade) UnmarshalText(b []byte) error {
	*s = map[string]shade{"red": 1, "green": 2}[string(b)]
	return nil
}

type rawIn struct {
	Raw   json.RawMessage            `json:"raw" validate:"required"`
	Many  map[string]json.RawMessage `json:"many" validate:"min=1"`
	Shade shade                      `json:"shade" validate:"min=1"`
	IP    net.IP                     `json:"ip" validate:"required"`
}

// z.unknown() has no .min: a required json.RawMessage made schemas.ts throw
// when it was imported, which took every schema of the app with it. A number
// that travels as text had the same trouble with .gte.
func TestRulesOnTypesWithTheirOwnJSON(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/raw", func(_ *aemeath.Ctx, in rawIn) (bool, error) { return true, nil })
	if code, body := askJSON(t, app, "POST", "/raw", `{"raw":{"a":1},"many":{"k":2},"shade":"red","ip":"10.0.0.1"}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	contains(t, "schemas.ts", app.ZodSchemas(),
		"  raw: z.unknown(),\n",
		"  many: z.record(z.string(), z.unknown()).refine(",
		"  shade: z.string().nullable().optional(),\n",
		"  ip: z.string().min(1),\n")
	contains(t, "client.ts", app.TypeScriptClient(), "raw: unknown;", "ip: string")
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc), `"raw":{}`, `"ip":{"minLength":1,"type":"string"}`, `"shade":{"nullable":true,"type":"string"}`)
}
