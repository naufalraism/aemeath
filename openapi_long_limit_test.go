package aemeath_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A length beyond int64 became a negative one in the document, which no tool
// accepts.
func TestALengthBeyondInt64InOpenAPI(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/x", func(*aemeath.Ctx, struct {
		A string         `json:"a" validate:"max=99999999999999999999"`
		B []int          `json:"b" validate:"max=9007199254740993"`
		C map[string]int `json:"c" validate:"min=2,max=1000"`
	}) (string, error) {
		return "", nil
	})
	doc, err := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"maxLength":99999999999999999999`, `"maxItems":9007199254740993`, `"minProperties":2`, `"maxProperties":1000`} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("no %s in %s", want, doc)
		}
	}
}
