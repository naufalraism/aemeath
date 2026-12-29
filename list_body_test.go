package aemeath_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type batchLine struct {
	SKU string `json:"sku" validate:"required,max=3"`
	N   int    `json:"n" validate:"min=1"`
}

type batchUser struct {
	Name  string      `json:"name" validate:"required"`
	Lines []batchLine `json:"lines" validate:"max=2"`
}

// The rules of the items count when the whole body is a list or a map. They
// were skipped without a word: a list of anything went to the handler.
func TestRulesInABodyThatIsAList(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	aemeath.POST(app, "/list", func(_ *aemeath.Ctx, in []batchUser) (string, error) { return fmt.Sprint(len(in)), nil })
	aemeath.POST(app, "/ptrs", func(_ *aemeath.Ctx, in *[]*batchUser) (string, error) { return fmt.Sprint(len(*in)), nil })
	aemeath.POST(app, "/map", func(_ *aemeath.Ctx, in map[string]batchUser) (string, error) { return fmt.Sprint(len(in)), nil })
	aemeath.POST(app, "/two", func(_ *aemeath.Ctx, in [2]batchUser) (string, error) { return "2", nil })
	aemeath.POST(app, "/deep", func(_ *aemeath.Ctx, in map[int][]batchLine) (string, error) { return fmt.Sprint(len(in)), nil })
	aemeath.POST(app, "/plain", func(_ *aemeath.Ctx, in []int) (string, error) { return fmt.Sprint(len(in)), nil })
	for _, c := range []struct{ path, body, want string }{
		{"/list", `[{"name":"a"},{"name":"b","lines":[{"sku":"x","n":1}]}]`, "200"},
		{"/list", `[]`, "200"}, {"/list", `null`, "200"}, {"/list", ``, "200"},
		{"/list", `[{"name":"a"},{}]`, "422 [1].name required"},
		{"/list", `[{"name":"a","lines":[{"sku":"toolong","n":0}]}]`, "422 [0].lines[0].sku max, [0].lines[0].n min"},
		{"/list", `[{"name":"a","lines":[{"sku":"x"}]}]`, "200"}, // n was not sent
		{"/list", `[{"name":"a","lines":[{"sku":"x","n":1},{"sku":"x","n":1},{"sku":"x","n":1}]}]`, "422 [0].lines max"},
		{"/list", `[null]`, "422 [0].name required"}, {"/list", `{}`, "400"},
		{"/ptrs", `[{"name":"a"},null]`, "422 [1].name required"}, {"/ptrs", `[{}]`, "422 [0].name required"}, {"/ptrs", `null`, "200"}, {"/ptrs", ``, "200"},
		{"/map", `{"k":{"name":"a"}}`, "200"}, {"/map", `{"b":{},"a":{}}`, "422 [a].name required, [b].name required"},
		{"/two", `[{"name":"a"},{"name":"b"}]`, "200"}, {"/two", `[{"name":"a"}]`, "422 [1].name required"}, {"/two", ``, "422 [0].name required, [1].name required"},
		{"/deep", `{"7":[{"sku":"x","n":1},{"n":0}]}`, "422 [7][1].sku required, [7][1].n min"},
		{"/plain", `[1,2]`, "200"},
	} {
		r := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		var e struct{ Errors []aemeath.FieldError }
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		var list []string
		for _, f := range e.Errors {
			list = append(list, f.Field+" "+f.Rule)
		}
		if got := strings.TrimSpace(fmt.Sprint(w.Code) + " " + strings.Join(list, ", ")); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.path, c.body, got, c.want)
		}
	}
	app = aemeath.New()
	app.SetMaxValidationErrors(3)
	aemeath.POST(app, "/list", func(_ *aemeath.Ctx, in []batchUser) (string, error) { return "", nil })
	r := httptest.NewRequest("POST", "/list", strings.NewReader("["+strings.TrimSuffix(strings.Repeat("{},", 1000), ",")+"]"))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if n := strings.Count(w.Body.String(), `"rule"`); n != 3 {
		t.Errorf("%d errors, 3 at most", n)
	}

	// A bad rule in the items is found at startup, as everywhere.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("an unknown rule in an item is accepted")
			}
		}()
		aemeath.POST(aemeath.New(), "/x", func(_ *aemeath.Ctx, _ []struct {
			A string `json:"a" validate:"requierd"`
		}) (string, error) {
			return "", nil
		})
	}()
}

// The generators know the body too: the TypeScript client had no way to send it.
func TestGeneratorsKnowABodyThatIsAList(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/list", func(_ *aemeath.Ctx, _ []batchUser) (string, error) { return "", nil })
	aemeath.PUT(app, "/map/{id}", func(_ *aemeath.Ctx, _ map[string][]int) (string, error) { return "", nil })
	aemeath.PATCH(app, "/two", func(_ *aemeath.Ctx, _ [2]batchUser) (string, error) { return "", nil })
	aemeath.GET(app, "/none", func(_ *aemeath.Ctx, _ []int) (string, error) { return "", nil })
	aemeath.POST(app, "/any", func(_ *aemeath.Ctx, _ any) (string, error) { return "", nil })
	dir := t.TempDir()
	if err := app.WriteTypeScript(dir); err != nil {
		t.Fatal(err)
	}
	has := func(file string, lines ...string) {
		t.Helper()
		b, err := os.ReadFile(dir + "/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range lines {
			if !strings.Contains(string(b), l+"\n") {
				t.Errorf("%s lacks %s", file, l)
			}
		}
		if strings.Contains(string(b), "getNoneBody") {
			t.Errorf("%s has a body for a GET", file)
		}
	}
	has("client.ts", "    postList: (input?: { body?: Array<BatchUser> }) =>", "    putMapById: (input: { path: { id: string }; body?: Record<string, Array<number>> }) =>",
		"    patchTwo: (input: { body: Array<BatchUser> }) =>", "    getNone: () =>", "    postAny: (input?: { body?: unknown }) =>", "export interface BatchUser {")
	has("schemas.ts", "export const postListBodySchema = z.array(z.lazy(() => BatchUserSchema));", "export const putMapByIdBodySchema = z.record(z.string(), z.array(z.number().int()));",
		"export const patchTwoBodySchema = z.array(z.lazy(() => BatchUserSchema)).min(2);", "export const postAnyBodySchema = z.unknown();")
	doc, err := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Paths map[string]map[string]struct {
			RequestBody *struct {
				Required bool
				Content  map[string]struct{ Schema json.RawMessage }
			}
			Responses map[string]any
		}
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path, method, schema string
		required             bool
	}{
		{"/list", "post", `{"items":{"$ref":"#/components/schemas/BatchUserInput"},"type":"array"}`, false},
		{"/map/{id}", "put", `{"additionalProperties":{"items":{"format":"int64","type":"integer"},"type":"array"},"type":"object"}`, false},
		{"/two", "patch", "", true}, {"/any", "post", `{}`, false},
	} {
		op := d.Paths[c.path][c.method]
		if op.RequestBody == nil || op.RequestBody.Required != c.required || c.schema != "" && string(op.RequestBody.Content["application/json"].Schema) != c.schema || op.Responses["422"] == nil || op.Responses["413"] == nil {
			t.Errorf("%s: %+v", c.path, op)
		}
	}
	if d.Paths["/none"]["get"].RequestBody != nil {
		t.Error("a GET has a body")
	}
}
