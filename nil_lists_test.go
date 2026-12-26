package aemeath_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type nilListRow struct {
	Name string            `json:"name"`
	Tags []string          `json:"tags"`
	Meta map[string]string `json:"meta"`
	Next *nilListRow       `json:"next"`
	Raw  []byte            `json:"raw"`
	Skip []string          `json:"skip,omitempty"`
	Any  any               `json:"any"`
	Own  ownJSON           `json:"own"`
	Many [][]string        `json:"many"`
}

// ownJSON writes its own JSON; Aemeath does not touch it.
type ownJSON struct{}

func (ownJSON) MarshalJSON() ([]byte, error) { return []byte(`null`), nil }

// A list without rows is [] and not null, however deep it is: a frontend
// that calls .map on null crashes, and only when there is no data yet.
func TestNilListsAreEmptyInResponses(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/rows", func(*aemeath.Ctx, struct{}) ([]nilListRow, error) { return nil, nil })
	aemeath.GET(app, "/map", func(*aemeath.Ctx, struct{}) (map[string]int, error) { return nil, nil })
	aemeath.GET(app, "/row", func(*aemeath.Ctx, struct{}) (nilListRow, error) {
		return nilListRow{Name: "<a>", Any: []int(nil), Many: [][]string{nil}}, nil
	})
	app.Handle("GET", "/sse", func(c *aemeath.Ctx) error {
		s, err := c.SSE()
		if err != nil {
			return err
		}
		return s.Send("rows", []int(nil))
	})
	get := func(path string) string {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: status %d", path, w.Code)
		}
		return w.Body.String()
	}
	for path, want := range map[string]string{
		"/rows": "[]\n",
		"/map":  "{}\n",
		// A nil pointer stays null: there is no "empty" one. <a> is escaped
		// as encoding/json does.
		"/row": `{"name":"\u003ca\u003e","tags":[],"meta":{},"next":null,"raw":"","any":[],"own":null,"many":[[]]}` + "\n",
		"/sse": "event: rows\ndata: []\n\n",
	} {
		if got := get(path); got != want {
			t.Errorf("%s:\n got %q\nwant %q", path, got, want)
		}
	}

	// The generated types say the same: no null for a list, still for a pointer.
	ts := app.TypeScriptClient()
	for _, want := range []string{"tags: Array<string>;", "meta: Record<string, string>;", "many: Array<Array<string>>;", "raw: string;", "next: NilListRow | null;", "request<Array<NilListRow>>", "request<Record<string, number>>"} {
		if !strings.Contains(ts, want) {
			t.Errorf("client.ts lacks %q:\n%s", want, ts[strings.Index(ts, "NilListRow"):])
		}
	}
	if zod := app.ZodSchemas(); !strings.Contains(zod, "tags: z.array(z.string()),") {
		t.Errorf("schemas.ts: tags may still be null:\n%s", zod)
	}
	b, err := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), `"nullable":true`); n != 1 { // next
		t.Errorf("OpenAPI has %d nullable schemas, want only the pointer's", n)
	}
}

// In a request null still means "not sent", for lists too.
func TestNilListsInRequestsStayOptional(t *testing.T) {
	app := aemeath.New()
	type in struct {
		Tags []string `json:"tags" validate:"max=2"`
	}
	aemeath.POST(app, "/x", func(_ *aemeath.Ctx, v in) (bool, error) { return v.Tags == nil, nil })
	r := httptest.NewRequest("POST", "/x", strings.NewReader(`{"tags":null}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Body.String() != "true\n" {
		t.Errorf("status %d: %s", w.Code, w.Body)
	}
	if ts := app.TypeScriptClient(); !strings.Contains(ts, "tags?: Array<string> | null") {
		t.Error("client.ts: the request no longer accepts null")
	}
}
