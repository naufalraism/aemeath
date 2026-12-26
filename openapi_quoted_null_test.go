package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type quotedIn struct {
	Price int64  `json:"price,string"`
	Sent  *int64 `json:"sent,string" validate:"required"`
}

// The server reads null for an optional `json:",string"` number, and the Zod
// schema says so; openapi.json did not. It allowed null for a required one.
func TestOpenAPINullOfQuotedNumbers(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/q", func(_ *aemeath.Ctx, in quotedIn) (quotedIn, error) { return in, nil })
	if code, got := askJSON(t, app, "POST", "/q", `{"price":null,"sent":"1"}`); code != 200 {
		t.Errorf("price null: %d %s", code, got)
	}
	if code, _ := askJSON(t, app, "POST", "/q", `{"sent":null}`); code != 422 {
		t.Errorf("sent null: %d", code)
	}
	var doc struct {
		Paths map[string]struct {
			Post struct{ RequestBody, Responses json.RawMessage }
		}
	}
	b, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	contains(t, "the request", string(doc.Paths["/q"].Post.RequestBody),
		`"price":{"nullable":true,"pattern":"^-?\\d+$","type":"string"}`, `"sent":{"pattern":"^-?\\d+$","type":"string"}`)
	contains(t, "the answer", string(b),
		`"price":{"pattern":"^-?\\d+$","type":"string"},"sent":{"nullable":true,"pattern":"^-?\\d+$","type":"string"}`)
}
