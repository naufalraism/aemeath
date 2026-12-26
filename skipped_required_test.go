package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type streetOf struct {
	Street string `json:"street" validate:"required"`
}

type account struct {
	Name string   `json:"name"`
	Home streetOf `json:"-"`
	Team string   `json:"-" header:"X-Team" validate:"required"`
}

type accountWithHash struct {
	Name string `json:"name"`
	Hash string `json:"-" validate:"required"`
}

// Nothing fills a field with json:"-", so a required one, or a struct with a
// required field in it, refused every request.
func TestRequiredFieldsThatAreLeftOut(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/list", func(_ *aemeath.Ctx, in struct {
		Accounts []struct {
			Home streetOf `json:"-"`
		} `json:"accounts"`
	}) (int, error) {
		return len(in.Accounts), nil
	})
	if code, body := askJSON(t, app, "POST", "/list", `{"accounts":[{}]}`); code != 200 {
		t.Errorf("a struct that is left out was checked: %d %s", code, body)
	}
	aemeath.POST(app, "/account", func(_ *aemeath.Ctx, in account) (string, error) { return in.Name, nil })
	code, body := askJSON(t, app, "POST", "/account", `{"name":"a"}`)
	if code != 422 {
		t.Errorf("X-Team is a header, so it can be required: %d %s", code, body)
	}
	contains(t, "the answer", body, `[{"field":"X-Team"`)

	contains(t, "the panic", panicText(func() {
		aemeath.POST(app, "/hash", func(*aemeath.Ctx, accountWithHash) (int, error) { return 0, nil })
	}), "field accountWithHash.Hash is required but never filled")
}
