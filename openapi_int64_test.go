package aemeath_test

import (
	"encoding/json"
	"testing"

	"github.com/naufalraism/aemeath"
)

// An int64 had no format, so nothing said how large it may be, and the Kotlin
// and Java clients made from openapi.json read it into 32 bits.
func TestOpenAPINamesTheSizeOfIntegers(t *testing.T) {
	type sizes struct {
		ID    int64  `json:"id"`
		N     int    `json:"n"`
		Small int32  `json:"small"`
		Tiny  uint8  `json:"tiny"`
		Big   uint64 `json:"big"`
	}
	app := aemeath.New()
	aemeath.GET(app, "/sizes", func(*aemeath.Ctx, struct{}) (sizes, error) { return sizes{}, nil })
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	contains(t, "openapi.json", string(doc),
		`"id":{"format":"int64","type":"integer"}`, `"n":{"format":"int64","type":"integer"}`,
		`"small":{"format":"int32","maximum":2147483647,"minimum":-2147483648,"type":"integer"}`,
		`"tiny":{"maximum":255,"minimum":0,"type":"integer"}`, `"big":{"minimum":0,"type":"integer"}`)
}
