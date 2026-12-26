package aemeath_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type twoBoundsIn struct {
	G    int            `json:"g" validate:"gt=5,min=3"`     // > 5
	L    int            `json:"l" validate:"lte=10,lt=10"`   // < 10
	E    int            `json:"e" validate:"min=5,gt=5"`     // > 5: same value, exclusive is tighter
	Name string         `json:"name" validate:"len=5,min=3"` // exactly 5
	Tags []string       `json:"tags" validate:"max=2,max=4"` // at most 2
	X    int            `json:"x" validate:"gt=5,gte=5"`     // > 5: a later inclusive rule does not loosen it
	M    map[string]int `json:"m" validate:"min=1,max=3"`
}

// When several rules bound the same side, the documents must show the one
// the server enforces, the tightest, not the last one written.
func TestTightestBoundIsDocumented(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/b", func(_ *aemeath.Ctx, in twoBoundsIn) (string, error) { return "", nil })
	b, _ := json.Marshal(app.OpenAPI(aemeath.Info{Title: "t"}))
	doc, ts := string(b), app.TypeScriptClient()
	for _, want := range []string{
		`"g":{"exclusiveMinimum":true,"format":"int64","minimum":5`,
		`"l":{"exclusiveMaximum":true,"format":"int64","maximum":10`,
		`"e":{"exclusiveMinimum":true,"format":"int64","minimum":5`,
		`"name":{"maxLength":5,"minLength":5`,
		`"tags":{"items":{"type":"string"},"maxItems":2`,
		`"x":{"exclusiveMinimum":true,"format":"int64","minimum":5`,
		`"maxProperties":3,"minProperties":1`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("OpenAPI: missing %s", want)
		}
	}
	for _, want := range []string{
		"/** @minimum 5 (minimum is exclusive) */ g",
		"/** @minLength 5 @maxLength 5 */ name",
	} {
		if !strings.Contains(ts, want) {
			t.Errorf("TypeScript: missing %s", want)
		}
	}
}
