package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type NullItem struct {
	Name string `json:"name" validate:"required"`
	Kids []*NullItem
}

type NullFree struct {
	Name string `json:"name" validate:"max=3"`
}

type NullIn struct {
	Items  []*NullItem          `json:"items"`
	Twice  []**NullItem         `json:"twice"`
	Prices map[string]*NullItem `json:"prices"`
	Rows   [][]*NullItem        `json:"rows"`
	Lists  []*[]NullItem        `json:"lists"`
	Pair   [2]*NullItem         `json:"pair"`
	One    *NullItem            `json:"one"`
	Free   []*NullFree          `json:"free"`
	Points []*float64           `json:"points"`
}

// null in a list of pointers is an item without its fields, as in a list of
// structs: the required ones were not asked for, and the handler, which had
// every reason to think that they were there, got a nil pointer.
func TestNullAsAnItem(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/x", func(_ *aemeath.Ctx, _ NullIn) (string, error) { return "ok", nil })
	aemeath.POST(app, "/list", func(_ *aemeath.Ctx, in []*NullItem) (string, error) { return in[0].Name, nil })
	aemeath.POST(app, "/map", func(_ *aemeath.Ctx, in map[string]*NullItem) (string, error) { return in["a"].Name, nil })
	for _, c := range [][3]string{
		{"/x", `{"items":[null]}`, `"items[0].name"`},
		{"/x", `{"items":[{"name":"a"},null,{"name":"b","Kids":[null]}]}`, `"items[1].name" "items[2].Kids[0].name"`},
		{"/x", `{"twice":[null]}`, `"twice[0].name"`},
		{"/x", `{"prices":{"eur":null}}`, `"prices[eur].name"`},
		{"/x", `{"rows":[[null],null]}`, `"rows[0][0].name"`},
		{"/list", `[null]`, `"[0].name"`},
		{"/map", `{"a":null}`, `"[a].name"`},
		// Nothing is asked of these.
		{"/x", `{"one":null,"items":null,"prices":null,"lists":[null],"free":[null],"points":[1,null],"pair":[{"name":"a"}]}`, ""},
		{"/x", `{}`, ""},
		{"/list", `[{"name":"a"}]`, ""},
	} {
		r := httptest.NewRequest("POST", c[0], strings.NewReader(c[1]))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		got := w.Body.String()
		want := strings.Fields(c[2])
		if (w.Code == 422) != (len(want) > 0) || w.Code != 422 && w.Code != 200 || strings.Count(got, `"field"`) != len(want) {
			t.Errorf("%s: %d %s", c[1], w.Code, got)
		}
		for _, f := range want {
			if !strings.Contains(got, `{"field":`+f+`,"rule":"required"`) {
				t.Errorf("%s: no error for %s: %s", c[1], f, got)
			}
		}
	}
}
