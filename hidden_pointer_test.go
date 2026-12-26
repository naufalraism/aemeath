package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type hiddenPaging struct {
	Page int    `query:"page"`
	Sort string `json:"sort"`
}

// Go cannot fill an embedded pointer to an unexported struct: a parameter in
// it crashed every request with a 500, and a JSON field got a 400.
func TestAnEmbeddedPointerToAnUnexportedStructPanics(t *testing.T) {
	type byPointer struct {
		*hiddenPaging
	}
	type inside struct {
		Items []byPointer `json:"items"`
	}
	type byValue struct {
		hiddenPaging
	}
	app := aemeath.New()
	const want = "embeds *hiddenPaging, a pointer to an unexported struct"
	contains(t, "the panic", panicText(func() {
		aemeath.POST(app, "/pointer", func(*aemeath.Ctx, byPointer) (int, error) { return 0, nil })
	}), want)
	contains(t, "the panic of a nested one", panicText(func() {
		aemeath.POST(app, "/inside", func(*aemeath.Ctx, inside) (int, error) { return 0, nil })
	}), want)
	aemeath.POST(app, "/value", func(_ *aemeath.Ctx, in byValue) (int, error) { return in.Page, nil })
	if code, got := askJSON(t, app, "POST", "/value?page=3", `{"sort":"up"}`); code != 200 || got != "3" {
		t.Errorf("embedded by value: %d %s", code, got)
	}
	aemeath.GET(app, "/out", func(*aemeath.Ctx, struct{}) (byPointer, error) { return byPointer{&hiddenPaging{Sort: "up"}}, nil })
	if _, got := askJSON(t, app, "GET", "/out", ""); got != `{"Page":0,"sort":"up"}` {
		t.Errorf("in a response it is fine: %s", got)
	}
}
