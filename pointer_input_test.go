package aemeath_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type PtrBody struct {
	ID   int              `path:"id" validate:"min=1"`
	Q    string           `query:"q" validate:"max=3"`
	H    string           `header:"X-H"`
	Name string           `json:"name" validate:"required,max=5"`
	Tags []string         `json:"tags" validate:"max=2"`
	Sub  *PtrSub          `json:"sub"`
	M    map[string]*int8 `json:"m"`
}

type PtrSub struct {
	N int `json:"n" validate:"gte=2"`
}

type PtrForm struct {
	ID   int      `path:"id"`
	Name string   `form:"name" validate:"required,max=5"`
	Tags []string `form:"tags"`
	Q    string   `query:"q" validate:"max=3"`
}

type PtrOut struct {
	A int      `json:"a"`
	L []string `json:"l"`
}

func ptrApp[B, BP, F, FP, O any](t *testing.T, body func(B) BP, form func(F) FP, out O) *aemeath.App {
	t.Helper()
	app := aemeath.New()
	aemeath.POST(app, "/body/{id}", func(_ *aemeath.Ctx, _ BP) (O, error) { return out, nil })
	aemeath.POST(app, "/form/{id}", func(_ *aemeath.Ctx, _ FP) (O, error) { return out, nil })
	aemeath.GET(app, "/get/{id}", func(_ *aemeath.Ctx, _ BP) (O, error) { return out, nil })
	aemeath.POST(app, "/list", func(_ *aemeath.Ctx, _ []BP) ([]O, error) { return []O{out}, nil })
	return app
}

// An input that is a pointer to a struct, or a pointer to one, is the struct:
// to the server and to everything that is written about it.
func TestAPointerAsTheInput(t *testing.T) {
	plain := ptrApp(t, func(b PtrBody) PtrBody { return b }, func(f PtrForm) PtrForm { return f }, PtrOut{A: 1})
	one := ptrApp(t, func(b PtrBody) *PtrBody { return &b }, func(f PtrForm) *PtrForm { return &f }, PtrOut{A: 1})
	two := ptrApp(t, func(b PtrBody) **PtrBody { p := &b; return &p }, func(f PtrForm) **PtrForm { p := &f; return &p }, PtrOut{A: 1})
	text := func(app *aemeath.App) map[string]string {
		doc, err := json.MarshalIndent(app.OpenAPI(aemeath.Info{}), "", " ")
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"OpenAPI": string(doc), "TypeScript": app.TypeScriptClient(), "Zod": app.ZodSchemas(), "hooks": app.ReactQueryHooks()}
	}
	do := func(app *aemeath.App, method, path, typ, body string) string {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if typ != "" {
			r.Header.Set("Content-Type", typ)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return http.StatusText(w.Code) + " " + w.Body.String()
	}
	const js, form, multi = "application/json", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x"
	part := func(name, value string) string {
		return "--x\r\nContent-Disposition: form-data; name=\"" + name + "\"\r\n\r\n" + value + "\r\n--x--\r\n"
	}
	for name, app := range map[string]*aemeath.App{"*T": one, "**T": two} {
		want := text(plain)
		for file, got := range text(app) {
			if file != "OpenAPI" && got != want[file] || file == "OpenAPI" && strings.ReplaceAll(got, "\n", "") != strings.ReplaceAll(want[file], "\n", "") {
				a, b := strings.Split(got, "\n"), strings.Split(want[file], "\n")
				for i := range min(len(a), len(b)) {
					if a[i] != b[i] {
						t.Errorf("%s, %s line %d:\n%s\nwant\n%s", name, file, i+1, a[i], b[i])
						break
					}
				}
			}
		}
		for _, r := range [][4]string{
			{"POST", "/body/1", js, `{"name":"a"}`}, {"POST", "/body/0", js, `{"name":"a"}`}, {"POST", "/body/x", js, `{"name":"a"}`}, {"POST", "/body/1?q=long", js, `{"name":"a"}`},
			{"POST", "/body/1", js, `{}`}, {"POST", "/body/1", js, `null`}, {"POST", "/body/1", js, ``}, {"POST", "/body/1", js, `[]`}, {"POST", "/body/1", js, `{"name":"toolong","tags":["1","2","3"],"sub":{"n":1},"m":{"a":null}}`},
			{"POST", "/body/1", js, `{"name":"a","sub":{"n":"x"}}`}, {"POST", "/body/1", js, `{"name":"a\u0000"}`}, {"POST", "/body/1", "", `{"name":"a"}`},
			{"POST", "/form/1", form, "name=a&tags=1&tags=2"}, {"POST", "/form/1", form, ""}, {"POST", "/form/x", form, "name=a"}, {"POST", "/form/1?q=long", form, "name=toolong"}, {"POST", "/form/1", js, "{}"}, {"POST", "/form/1", form, "name=%00"},
			{"POST", "/form/1", multi, part("name", "a")}, {"POST", "/form/1", multi, part("tags", "a")}, {"POST", "/form/x", multi, part("name", "a")}, {"POST", "/form/1", multi, "--x"},
			{"GET", "/get/1", "", ""}, {"GET", "/get/0?q=long", "", ""}, {"GET", "/get/x", "", ""},
			{"POST", "/list", js, `[{"name":"a"},{}]`}, {"POST", "/list", js, `[null]`}, {"POST", "/list", js, `[]`},
		} {
			got, want := do(app, r[0], r[1], r[2], r[3]), do(plain, r[0], r[1], r[2], r[3])
			if got != want {
				t.Errorf("%s: %v\n%swant %s", name, r, got, want)
			}
		}
	}
}
