package aemeath_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// /openapi.json was built again for every request: 6 ms and 4.5 MB for 100
// routes, and anyone may ask for it.
func TestOpenAPIIsBuiltOnce(t *testing.T) {
	app := aemeath.New()
	app.EnableDocs(aemeath.Info{Title: "T", Version: "1"})
	type in struct {
		Name string `json:"name" validate:"required"`
	}
	add := func(path string) {
		aemeath.POST(app, path, func(_ *aemeath.Ctx, in in) (in, error) { return in, nil })
	}
	for _, p := range []string{"/a", "/b", "/c", "/d", "/e", "/f", "/g", "/h"} {
		add(p)
	}
	first := fetch(app, "/openapi.json")
	if first.Code != http.StatusOK || first.Header().Get("Content-Type") != "application/json" || !strings.Contains(first.Body.String(), `"/h"`) || !strings.HasSuffix(first.Body.String(), "}\n") {
		t.Fatalf("%d %v %.200s", first.Code, first.Header(), first.Body)
	}
	if n := testing.AllocsPerRun(20, func() { fetch(app, "/openapi.json") }); n > 60 {
		t.Errorf("%v allocations for a document that is there already", n)
	}
	if again := fetch(app, "/openapi.json"); again.Body.String() != first.Body.String() {
		t.Error("the second answer differs")
	}
	add("/late")
	if !strings.Contains(fetch(app, "/openapi.json").Body.String(), `"/late"`) {
		t.Error("a route added later is missing")
	}
}
