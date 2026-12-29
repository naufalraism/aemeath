package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// 0.1 in a float32 is 0.10000000149..., which max=0.1 refused and oneof=0.1 0.2
// never was: the rules look at the number that was sent.
func TestRulesOfAFloat32(t *testing.T) {
	app := aemeath.New()
	type in struct {
		Max   float32  `json:"max" validate:"max=0.1"`
		Min   float32  `json:"min" validate:"min=0.7"`
		Gt    float32  `json:"gt" validate:"gt=0.1"`
		Lt    float32  `json:"lt" validate:"lt=0.7"`
		One   float32  `json:"one" validate:"oneof=0.1 0.2 3"`
		Ptr   *float32 `json:"ptr" validate:"max=0.3"`
		Query float32  `query:"query" validate:"max=0.1"`
	}
	aemeath.POST(app, "/", func(*aemeath.Ctx, in) (string, error) { return "ok", nil })
	for body, bad := range map[string]string{
		`{"max":0.1}`: "", `{"max":0.09}`: "", `{"max":0.11}`: "max", `{"max":0.1000001}`: "max",
		`{"min":0.7}`: "", `{"min":0.71}`: "", `{"min":0.69}`: "min", `{"min":0.6999999}`: "min",
		`{"gt":0.1}`: "gt", `{"gt":0.1000001}`: "", `{"lt":0.7}`: "lt", `{"lt":0.6999999}`: "",
		`{"one":0.1}`: "", `{"one":0.2}`: "", `{"one":3}`: "", `{"one":0.3}`: "one", `{"ptr":0.3}`: "", `{"ptr":0.4}`: "ptr", `{"max":-3e38}`: "", `{"max":3e38}`: "max",
	} {
		r := httptest.NewRequest("POST", "/?query=0.1", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if (w.Code == 200) != (bad == "") || strings.Count(w.Body.String(), `"field"`) > 1 || bad != "" && !strings.Contains(w.Body.String(), `"field":"`+bad+`"`) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
}
