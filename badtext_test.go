package aemeath_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type textIn struct {
	ID    string            `path:"id"`
	Q     string            `query:"q"`
	Tags  []string          `query:"tag"`
	H     string            `header:"X-Note"`
	Name  string            `json:"name"`
	Items []string          `json:"items"`
	Meta  map[string]string `json:"meta"`
	Any   any               `json:"any"`
	Raw   []byte            `json:"raw"` // base64: any bytes, NUL included
}

type textForm struct {
	Title string   `form:"title"`
	Tags  []string `form:"tag"`
}

// A NUL character or invalid UTF-8 in a string is never meaningful text,
// and databases refuse it (PostgreSQL: "invalid byte sequence"), which
// turned such requests into 500 errors. They are 400 at binding now.
func TestNULAndInvalidUTF8AreBadRequests(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/t/{id}", func(_ *aemeath.Ctx, in textIn) (string, error) { return "ok", nil })
	aemeath.POST(app, "/f", func(_ *aemeath.Ctx, in textForm) (string, error) { return "ok", nil })
	post := func(target, ct, body string, h map[string]string) int {
		r := httptest.NewRequest("POST", target, strings.NewReader(body))
		r.Header.Set("Content-Type", ct)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code
	}
	js := "application/json"
	for name, c := range map[string]struct {
		target, ct, body string
		h                map[string]string
		want             int
	}{
		"fine":                {"/t/1?q=a&tag=b", js, `{"name":"x","items":["y"],"meta":{"k":"v"},"any":["z"],"raw":"AAE="}`, nil, 200},
		"escaped backslash-u": {"/t/1", js, `{"name":"\\u0000 is how JSON writes NUL"}`, nil, 200},
		"path NUL":            {"/t/a%00b", js, `{}`, nil, 400},
		"path bad UTF-8":      {"/t/%ff%fe", js, `{}`, nil, 400},
		"query NUL":           {"/t/1?q=a%00b", js, `{}`, nil, 400},
		"query bad UTF-8":     {"/t/1?q=%ff", js, `{}`, nil, 400},
		"repeated query":      {"/t/1?tag=a&tag=%00", js, `{}`, nil, 400},
		"header bad UTF-8":    {"/t/1", js, `{}`, map[string]string{"X-Note": "\xff"}, 400},
		"JSON NUL":            {"/t/1", js, `{"name":"a\u0000b"}`, nil, 400},
		"JSON NUL in list":    {"/t/1", js, `{"items":["ok","\u0000"]}`, nil, 400},
		"JSON NUL in map key": {"/t/1", js, `{"meta":{"\u0000":"v"}}`, nil, 400},
		"JSON NUL in any":     {"/t/1", js, `{"any":{"x":["\u0000"]}}`, nil, 400},
		"form NUL":            {"/f", "application/x-www-form-urlencoded", "title=" + url.QueryEscape("a\x00b"), nil, 400},
		"form bad UTF-8":      {"/f", "application/x-www-form-urlencoded", "title=%ff", nil, 400},
		"form fine":           {"/f", "application/x-www-form-urlencoded", "title=hello&tag=a&tag=b", nil, 200},
		"form repeated NUL":   {"/f", "application/x-www-form-urlencoded", "tag=a&tag=%00", nil, 400},
	} {
		if got := post(c.target, c.ct, c.body, c.h); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}

	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("title", "a\x00b")
	_ = w.Close()
	r := httptest.NewRequest("POST", "/f", &b)
	r.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("multipart NUL: %d, want 400", rec.Code)
	}
}
