package aemeath_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type paramIn struct {
	Name  string `json:"name" validate:"required,max=50"`
	Code  string `json:"code" validate:"pattern=^[A-Z]{3}$"`
	Level int    `json:"level" validate:"oneof=1 2 3"`
}

// rawErrors returns the "errors" array of a 422 as plain maps, so the test
// sees which keys are in the JSON and which are not.
func rawErrors(t *testing.T, w *httptest.ResponseRecorder) map[string]map[string]any {
	t.Helper()
	if w.Code != 422 {
		t.Fatalf("want 422, got %d %s", w.Code, w.Body)
	}
	var e struct {
		Errors []map[string]any `json:"errors"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	m := map[string]map[string]any{}
	for _, fe := range e.Errors {
		m[fe["field"].(string)] = fe
	}
	return m
}

// A frontend that writes its own messages ("Nama maksimal 50 karakter")
// needs the rule's value, not only its name: the JSON carries it as "param",
// and leaves it out for a rule that has none.
func TestValidationErrorsCarryTheRuleValue(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/p", func(c *aemeath.Ctx, in paramIn) (paramIn, error) { return in, nil })

	body := `{"name":"` + strings.Repeat("a", 58) + `","code":"ab","level":7}`
	r := httptest.NewRequest("POST", "/p", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	m := rawErrors(t, serve(app, r))
	for field, want := range map[string]string{"name": "50", "code": "^[A-Z]{3}$", "level": "1 2 3"} {
		if got := m[field]["param"]; got != want {
			t.Errorf("%s: param = %v, want %q (%v)", field, got, want, m[field])
		}
	}

	r = httptest.NewRequest("POST", "/p", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	m = rawErrors(t, serve(app, r))
	if _, ok := m["name"]["param"]; ok || m["name"]["rule"] != "required" {
		t.Errorf("required has no value, so no param: %v", m["name"])
	}

	// The same for the file rules of a form.
	app = formApp(t)
	big := append(append([]byte{}, png...), bytes.Repeat([]byte{0}, 2048)...)
	m = rawErrors(t, serve(app, multipartReq(t, url.Values{"title": {"Hello"}}, []part{{"avatar", "big.png", big}})))
	if m["avatar"]["param"] != "1KB" {
		t.Errorf("maxsize: %v", m["avatar"])
	}
	m = rawErrors(t, serve(app, multipartReq(t, url.Values{"title": {"Hello"}}, []part{{"avatar", "evil.png", []byte("<?php echo 1;")}})))
	if m["avatar"]["param"] != "image/png,image/jpeg" {
		t.Errorf("accept: %v", m["avatar"])
	}

	// The Go client reads it back.
	var fe aemeath.FieldError
	_ = json.Unmarshal([]byte(`{"field":"name","rule":"max","param":"50","message":"x"}`), &fe)
	if fe.Param != "50" {
		t.Errorf("FieldError.Param = %q", fe.Param)
	}
}
