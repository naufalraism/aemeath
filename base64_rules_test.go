package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

type signature struct {
	Sig  []byte  `json:"sig" validate:"max=4"`
	Key  []byte  `json:"key" validate:"len=2"`
	Must []byte  `json:"must" validate:"required"`
	Ptr  *[]byte `json:"ptr" validate:"min=5"`
}

// The rules of a []byte count bytes, but the Zod schema counted the
// characters of its base64, which are more: four bytes failed max=4.
// openapi.json said maxItems, which means nothing on a string.
func TestRulesOfBytesCountBytes(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/sign", func(*aemeath.Ctx, signature) (bool, error) { return true, nil })
	for body, want := range map[string]int{
		`{"must":"AQ==","sig":"AQIDBA==","key":"AQI=","ptr":"AQIDBAU="}`: 200,
		`{"must":"AQ==","sig":"AQIDBAU="}`:                               422,
		`{"must":""}`:                                                    422,
		`{"must":"abc"}`:                                                 400,
	} {
		if code, got := askJSON(t, app, "POST", "/sign", body); code != want {
			t.Errorf("%s: %d %s, want %d", body, code, got, want)
		}
	}
	size := `.refine((v) => Math.floor((v.replace(/[\r\n=]/g, "").length * 3) / 4) `
	contains(t, "schemas.ts", app.ZodSchemas(), `"must be base64")`+size+`<= 4, "must contain at most 4 items").nullable()`, size+`=== 2,`, size+`>= 5,`, `"must be base64").min(1),`)
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc),
		`"sig":{"format":"byte","maxLength":8,"nullable":true,"type":"string"}`,
		`"key":{"format":"byte","maxLength":4,"minLength":4,"nullable":true,"type":"string"}`,
		`"must":{"format":"byte","minLength":1,"type":"string"}`,
		`"ptr":{"format":"byte","minLength":8,"nullable":true,"type":"string"}`)
}
