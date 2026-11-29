package aemeath_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

type exampleIn struct {
	Quoted int64     `json:"quoted,string" example:"5"`
	Big    int64     `json:"big" example:"9007199254740993"`
	Price  float64   `json:"price" example:"2.5"`
	Ptr    *int      `json:"ptr" example:"7"`
	Name   string    `json:"name" example:"42"`
	IDs    []int     `json:"ids" example:"[1,2]"`
	OK     bool      `json:"ok" example:"true"`
	When   time.Time `json:"when" example:"2026-11-29T10:00:00Z"`
}

// The example of a field is written into /openapi.json with the type the
// field has on the wire: a `json:",string"` number is a string, an integer
// keeps every digit, a list is a list.
func TestExamplesHaveTheTypeOfTheirField(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/x", func(c *aemeath.Ctx, in exampleIn) (struct{}, error) { return struct{}{}, nil })
	op := app.OpenAPI(aemeath.Info{Title: "t"})["paths"].(map[string]any)["/x"].(map[string]any)["post"].(map[string]any)
	props := op["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)
	want := map[string]any{
		"quoted": "5",
		"big":    int64(9007199254740993),
		"price":  2.5,
		"ptr":    int64(7),
		"name":   "42",
		"ids":    []int{1, 2},
		"ok":     true,
		"when":   "2026-11-29T10:00:00Z",
	}
	for name, w := range want {
		got := props[name].(map[string]any)["example"]
		if fmt.Sprintf("%T %v", got, got) != fmt.Sprintf("%T %v", w, w) {
			t.Errorf("%s: example %T %v, want %T %v", name, got, got, w, w)
		}
	}
}
