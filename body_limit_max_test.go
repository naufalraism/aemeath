package aemeath_test

import (
	"math"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// empty one, and the data was dropped without a word.
func TestTheLargestBodyLimitReadsTheBody(t *testing.T) {
	app := aemeath.New()
	app.SetMaxBodyBytes(math.MaxInt64)
	aemeath.POST(app, "/", func(c *aemeath.Ctx, in struct {
		Name string `json:"name"`
	}) (string, error) {
		return in.Name, nil
	})
	if w := postJSON(app, `{"name":"ana"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "ana") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
