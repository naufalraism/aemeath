package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A PATCH has three cases for a field: not sent (leave it), null (clear it)
// and a value. In a pointer the first two look the same.
func TestSentTellsNullFromMissing(t *testing.T) {
	type base struct {
		Note *string `json:"note"`
	}
	type in struct {
		base
		ID    int     `path:"id"`
		Title *string `json:"title" validate:"min=1"`
		Due   *string `json:"due"`
		Count int     `json:"count"`
	}
	app := aemeath.New()
	aemeath.PATCH(app, "/items/{id}", func(c *aemeath.Ctx, v in) (string, error) {
		out := ""
		for _, name := range []string{"title", "due", "count", "note"} {
			if c.Sent(name) {
				out += name + " "
			}
		}
		if v.Due == nil {
			return out + "due=nil", nil
		}
		return out + "due=" + *v.Due, nil
	})
	aemeath.PATCH(app, "/typo", func(c *aemeath.Ctx, _ in2) (bool, error) { return c.Sent("dew"), nil })
	aemeath.PATCH(app, "/param/{id}", func(c *aemeath.Ctx, _ in) (bool, error) { return c.Sent("id"), nil })
	app.Handle("PATCH", "/plain", func(c *aemeath.Ctx) error { c.Sent("due"); return nil })

	patch := func(path, body string) (int, string) {
		r := httptest.NewRequest("PATCH", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code, strings.Trim(strings.TrimSpace(w.Body.String()), `"`)
	}
	for body, want := range map[string]string{
		``:                           "due=nil",
		`null`:                       "due=nil",
		`{}`:                         "due=nil",
		`{"due":null}`:               "due due=nil",
		`{"due":"x"}`:                "due due=x",
		`{"DUE":"x"}`:                "due due=x", // encoding/json reads any case
		`{"count":0,"title":"a"}`:    "title count due=nil",
		`{"note":null,"other":true}`: "note due=nil",
	} {
		if code, got := patch("/items/1", body); code != 200 || got != want {
			t.Errorf("%s: %d %q, want %q", body, code, got, want)
		}
	}
	// A name that is not a field of the JSON body is a mistake in the
	// program: it must not quietly be "not sent".
	for path, want := range map[string]string{
		"/typo":    `no field "dew"`,
		"/param/1": `no field "id"`,
		"/plain":   "typed route",
	} {
		func() {
			defer func() {
				if msg, _ := recover().(string); !strings.Contains(msg, want) {
					t.Errorf("%s: panic %q, want %q", path, msg, want)
				}
			}()
			patch(path, `{}`)
		}()
	}
}

type in2 struct {
	Due *string `json:"due"`
}
