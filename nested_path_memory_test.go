package aemeath_test

import (
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/naufalraism/aemeath"
)

type treeNode struct {
	Name     string     `json:"name" validate:"max=5"`
	Children []treeNode `json:"children"`
}

func postJSON(app *aemeath.App, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

// The name of every field was written out on the way down, for an error that
// mostly does not come: in a tree 4,900 deep that is 60 KB for each level.
// Eight requests of 71 KiB made the server take 2.8 GB.
func TestValidatingADeepTreeTakesLittleMemory(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/", func(c *aemeath.Ctx, _ treeNode) (string, error) { return "ok", nil })
	body := strings.Repeat(`{"children":[`, 4900) + `{}` + strings.Repeat(`]}`, 4900)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if w := postJSON(app, body); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	runtime.ReadMemStats(&after)
	if got := (after.TotalAlloc - before.TotalAlloc) >> 20; got > 60 {
		t.Errorf("a body of %d KiB took %d MiB", len(body)>>10, got)
	}
}

type longKeyIn struct {
	M map[string][]struct {
		Name string `json:"name" validate:"required"`
	} `json:"m"`
}

// A name in an error holds the keys the client chose, once per error: 1 MB
// came back as 95 MB.
func TestErrorsDoNotRepeatALongKey(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/", func(c *aemeath.Ctx, _ longKeyIn) (string, error) { return "", nil })
	fields := func(body string) []string {
		w := postJSON(app, body)
		var out struct{ Errors []aemeath.FieldError }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 422 {
			t.Fatal(w.Code, err)
		}
		if w.Body.Len() > 200<<10 {
			t.Errorf("%d bytes were answered with %d", len(body), w.Body.Len())
		}
		var names []string
		for _, e := range out.Errors {
			names = append(names, e.Field)
		}
		return names
	}
	for _, key := range []string{strings.Repeat("k", 900_000), strings.Repeat("é", 400_000), "x" + strings.Repeat("é", 400_000)} {
		names := fields(`{"m":{"` + key + `":[{}` + strings.Repeat(",{}", 99) + `]}}`)
		if len(names) != 100 || !strings.HasPrefix(names[7], "m["+key[:100]) || !strings.HasSuffix(names[7], "][7].name") || !utf8.ValidString(names[7]) || strings.Contains(names[7], "\uFFFD") {
			t.Errorf("the 8th of %d names is %q", len(names), names[7])
		}
	}
	// A name of an ordinary length is whole.
	key := strings.Repeat("k", 900)
	if names := fields(`{"m":{"` + key + `":[{}]}}`); names[0] != "m["+key+"][0].name" {
		t.Errorf("a name of %d bytes was cut: %q", len(names[0]), names[0])
	}
}

func TestNamesOfNestedFieldsInErrors(t *testing.T) {
	type leaf struct {
		N int `json:"n" validate:"min=1"`
	}
	type mid struct {
		L    leaf            `json:"l"`
		List []leaf          `json:"list"`
		M    map[string]leaf `json:"m"`
		P    *leaf           `json:"p"`
		LL   [][]leaf        `json:"ll"`
	}
	type in struct {
		N   int `json:"n" validate:"min=1"`
		Mid mid `json:"mid"`
	}
	app := aemeath.New()
	aemeath.POST(app, "/", func(c *aemeath.Ctx, _ in) (string, error) { return "", nil })
	w := postJSON(app, `{"n":0,"mid":{"l":{"n":0},"list":[{"n":1},{"n":0}],"m":{"b":{"n":0},"a":{"n":0}},"p":{"n":0},"ll":[[{"n":1}],[{"n":1},{"n":0}]]}}`)
	var out struct{ Errors []aemeath.FieldError }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range out.Errors {
		got = append(got, e.Field)
	}
	want := "n mid.l.n mid.list[1].n mid.m[a].n mid.m[b].n mid.p.n mid.ll[1][1].n"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %v\nwant [%s]", got, want)
	}
}
