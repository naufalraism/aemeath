package aemeath_test

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type capItem struct {
	Name string `json:"name" validate:"required"`
}

type capIn struct {
	Items []capItem `json:"items"`
}

type capForm struct {
	A string `form:"a" validate:"min=3"`
	B string `form:"b" validate:"min=3"`
	C string `form:"c" validate:"min=3"`
}

func TestMaxValidationErrors(t *testing.T) {
	newCapApp := func(limit *int) *aemeath.App {
		app := aemeath.New()
		if limit != nil {
			app.SetMaxValidationErrors(*limit)
		}
		aemeath.POST(app, "/json", func(_ *aemeath.Ctx, _ capIn) (struct{}, error) { return struct{}{}, nil })
		aemeath.POST(app, "/form", func(_ *aemeath.Ctx, _ capForm) (struct{}, error) { return struct{}{}, nil })
		return app
	}
	body := `{"items":[` + strings.TrimSuffix(strings.Repeat(`{},`, 250), ",") + `]}`

	count := func(app *aemeath.App, path, contentType, body string) int {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != 422 {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		return strings.Count(rec.Body.String(), `"rule":`)
	}
	two, none := 2, 0
	for _, tc := range []struct {
		name       string
		limit      *int
		json, form int
	}{
		{"default (100)", nil, 100, 3},
		{"2", &two, 2, 2},
		{"0, no limit", &none, 250, 3},
	} {
		app := newCapApp(tc.limit)
		form := url.Values{"a": {"x"}, "b": {"y"}, "c": {"z"}}.Encode()
		if got := count(app, "/json", "application/json", body); got != tc.json {
			t.Errorf("limit %s: JSON reported %d errors, want %d", tc.name, got, tc.json)
		}
		if got := count(app, "/form", "application/x-www-form-urlencoded", form); got != tc.form {
			t.Errorf("limit %s: form reported %d errors, want %d", tc.name, got, tc.form)
		}
	}
	// The first errors are the ones reported, in order.
	three := 3
	app := newCapApp(&three)
	req := httptest.NewRequest("POST", "/json", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	for i, want := range []string{"items[0].name", "items[1].name", "items[2].name"} {
		if !strings.Contains(rec.Body.String(), `"`+want+`"`) {
			t.Errorf("error %d: %s missing in %s", i, want, rec.Body.String())
		}
	}
}
