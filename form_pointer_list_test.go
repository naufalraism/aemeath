package aemeath_test

import (
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A list in a form behind a pointer, however deep: registering accepted
// **[]string, and every request with it answered 500.
func TestFormListsBehindPointers(t *testing.T) {
	type in struct {
		A *[]string  `form:"a"`
		B **[]int    `form:"b"`
		C []*string  `form:"c"`
		D ***string  `form:"d"`
		E **[]*int64 `form:"e"`
	}
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	aemeath.POST(app, "/f", func(_ *aemeath.Ctx, x in) (string, error) {
		s := ""
		if x.A != nil {
			s += fmt.Sprint(*x.A)
		}
		if x.B != nil {
			s += fmt.Sprint(**x.B)
		}
		for _, c := range x.C {
			s += *c
		}
		if x.D != nil {
			s += ***x.D
		}
		if x.E != nil {
			for _, e := range **x.E {
				s += fmt.Sprint(*e)
			}
		}
		return s, nil
	})
	var multi strings.Builder
	mw := multipart.NewWriter(&multi)
	for _, kv := range [][2]string{{"a", "1"}, {"a", "2"}, {"b", "3"}, {"b", "4"}, {"c", "5"}, {"c", "6"}, {"d", "7"}, {"e", "8"}, {"e", "9"}} {
		_ = mw.WriteField(kv[0], kv[1])
	}
	_ = mw.Close()
	for _, c := range [][3]string{
		{"application/x-www-form-urlencoded", "a=1&a=2&b=3&b=4&c=5&c=6&d=7&e=8&e=9", `"[1 2][3 4]56789"`},
		{mw.FormDataContentType(), multi.String(), `"[1 2][3 4]56789"`},
		{"application/x-www-form-urlencoded", "", `""`},
	} {
		r := httptest.NewRequest("POST", "/f", strings.NewReader(c[1]))
		r.Header.Set("Content-Type", c[0])
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != c[2] {
			t.Errorf("%s: %d %s", c[0], w.Code, got)
		}
	}
}
