package aemeath_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/tsnames"
)

type pageOf[T any] struct {
	Items []T `json:"items"`
}

type pairOf[A, B any] struct {
	A A `json:"a"`
	B B `json:"b"`
}

// The names of generic types had the import path of their arguments in them:
// PageOfgithubcomyoushopmodelsUser.
func TestNamesOfGenericTypes(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/a", func(*aemeath.Ctx, struct{}) (v pageOf[found], err error) { return })
	aemeath.GET(app, "/b", func(*aemeath.Ctx, struct{}) (v pairOf[map[string][]found, pageOf[*found]], err error) { return })
	aemeath.GET(app, "/c", func(*aemeath.Ctx, struct{}) (v pageOf[tsnames.Blob], err error) { return })
	aemeath.GET(app, "/d", func(*aemeath.Ctx, struct{}) (v pageOf[int], err error) { return })
	client := app.TypeScriptClient()
	contains(t, "client.ts", client,
		"interface PageOfFound {", "interface PageOfFound2 {", // pageOf[found] and pageOf[*found]
		"interface PairOfMapStringFoundPageOfFound {", "interface PageOfBlob {", "interface PageOfInt {")
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc), `"PageOfFound":{`, `"PageOfFound2":{`, `"PairOfMapStringFoundPageOfFound":{`)
	if strings.Contains(strings.ToLower(client+string(doc)), "naufalraism") {
		t.Error("an import path is still in a name")
	}
}
