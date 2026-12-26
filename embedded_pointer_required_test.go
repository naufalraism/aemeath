package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type geo struct {
	Lat *float64 `json:"lat" validate:"required"`
}

type Place struct {
	Geo  geo   `json:"geo"`
	Tags []geo `json:"tags"`
	Next *geo  `json:"next"`
}

type visit struct {
	*Place
	Note string `json:"note"`
}

type loop struct {
	*LoopInner
	ID *int `json:"id" validate:"required"`
}

type LoopInner struct {
	Loop loop `json:"loop"`
}

// With an embedded pointer, a required field was asked for, but a struct with
// one in it was not: {} passed although the types say that geo is required.
func TestAnEmbeddedPointerDoesNotHideRequiredFields(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/visit", func(*aemeath.Ctx, visit) (bool, error) { return true, nil })
	for body, want := range map[string]int{
		`{}`:                            422,
		`{"note":"x"}`:                  422,
		`{"geo":{}}`:                    422,
		`{"geo":{"lat":0}}`:             200,
		`{"geo":{"lat":1},"tags":[{}]}`: 422,
	} {
		if code, got := askJSON(t, app, "POST", "/visit", body); code != want {
			t.Errorf("%s: %d %s, want %d", body, code, got, want)
		}
	}
	_, got := askJSON(t, app, "POST", "/visit", `{}`)
	contains(t, "the answer", got, `"errors":[{"field":"geo","rule":"required","message":"is required"}]`)

	// A type that leads back to itself must not send the check round for ever.
	aemeath.POST(app, "/loop", func(*aemeath.Ctx, loop) (bool, error) { return true, nil })
	if code, _ := askJSON(t, app, "POST", "/loop", `{"id":1}`); code != 422 {
		t.Errorf("/loop: %d", code)
	}
}
