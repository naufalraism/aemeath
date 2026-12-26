package aemeath_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type bigBoundsIn struct {
	Max  int64  `json:"max" validate:"max=9007199254740993"`
	Gt   int64  `json:"gt" validate:"gt=-9007199254740995"`
	Pick int64  `json:"pick" validate:"oneof=9007199254740993 9007199254740995"`
	Low  uint64 `json:"low" validate:"gte=-9007199254740993"` // looser than the type: left out
	Gte  int64  `json:"gte" validate:"gte=-9007199254740997"`
	Lt   int64  `json:"lt" validate:"lt=9007199254740999"`
}

// Since v0.21.0 the server compares large integers exactly; the documents
// and generated code must state the same bounds, not the float64 next to
// them (9007199254740993 was written as 9007199254740992).
func TestLargeIntegerBoundsAreWrittenExactly(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/b", func(_ *aemeath.Ctx, in bigBoundsIn) (string, error) { return "", nil })
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{Title: "t"}))
	zod, ts := app.ZodSchemas(), app.TypeScriptClient()
	for _, c := range []struct{ where, text, want string }{
		{"OpenAPI", string(doc), `"maximum":9007199254740993`},
		{"OpenAPI", string(doc), `"exclusiveMinimum":true,"format":"int64","minimum":-9007199254740995`},
		{"OpenAPI", string(doc), `"enum":[9007199254740993,9007199254740995,null]`},
		{"OpenAPI", string(doc), `"minimum":-9007199254740997`},
		{"OpenAPI", string(doc), `"exclusiveMaximum":true,"format":"int64","maximum":9007199254740999`},
		{"Zod", zod, ".lte(9007199254740993)"},
		{"Zod", zod, ".gte(-9007199254740997)"},
		{"Zod", zod, ".lt(9007199254740999)"},
		{"Zod", zod, ".gt(-9007199254740995)"},
		{"Zod", zod, "z.literal(9007199254740993), z.literal(9007199254740995)"},
		{"TypeScript", ts, "@maximum 9007199254740993"},
		{"TypeScript", ts, "@minimum -9007199254740995"},
	} {
		if !strings.Contains(c.text, c.want) {
			t.Errorf("%s: missing %s", c.where, c.want)
		}
	}
	if strings.Contains(string(doc), "-9007199254740993") {
		t.Error("OpenAPI documents gte=-9007199254740993 on a uint64, whose own minimum 0 is tighter")
	}
}
