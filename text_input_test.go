package aemeath_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// idList is read from one text, ?ids=1,2,3, and written as a list.
type idList []int

func (l *idList) UnmarshalText(b []byte) error {
	*l = nil
	for s := range strings.SplitSeq(string(b), ",") {
		n, err := strconv.Atoi(s)
		if err != nil {
			return err
		}
		*l = append(*l, n)
	}
	return nil
}

// spot reads itself from "x:y"; nothing can fill one from a part.
type spots []struct{ X, Y int }

func (s *spots) UnmarshalText(b []byte) error {
	*s = make(spots, 1)
	_, err := fmt.Sscanf(string(b), "%d:%d", &(*s)[0].X, &(*s)[0].Y)
	return err
}

// tint is written as text and read as a number: it has no UnmarshalText.
type tint int

func (tint) MarshalText() ([]byte, error) { return []byte("red"), nil }

// mood is read from text and written as a number.
type mood int

func (m *mood) UnmarshalText(b []byte) error { *m = mood(len(b)); return nil }

// A list with UnmarshalText was filled value by value all the same, so every
// request with ?ids=1,2,3 was refused with a 400.
func TestAListThatReadsItselfFromText(t *testing.T) {
	type in struct {
		IDs   idList  `query:"ids"`
		IDsP  *idList `query:"ids_p"`
		Spots spots   `query:"spots"`
	}
	type form struct {
		IDs   idList  `form:"ids"`
		IDsP  *idList `form:"ids_p"`
		Spots spots   `form:"spots"`
	}
	app := aemeath.New()
	aemeath.GET(app, "/", func(_ *aemeath.Ctx, in in) ([]any, error) { return []any{in.IDs, in.IDsP, in.Spots}, nil })
	aemeath.POST(app, "/", func(_ *aemeath.Ctx, in form) ([]any, error) { return []any{in.IDs, in.IDsP, in.Spots}, nil })
	for q, want := range map[string]string{
		"":                               `200 [[],null,[]]`,
		"ids=1,2,3":                      `200 [[1,2,3],null,[]]`,
		"ids=1&ids=2":                    `200 [[1,2],null,[]]`, // as before
		"ids_p=4,5&spots=1:2":            `200 [[],[4,5],[{"X":1,"Y":2}]]`,
		"ids=1,x":                        `400`,
		"spots=1:2&spots=3:4":            `400`,
		url.Values{"ids": {""}}.Encode(): `200 [[],null,[]]`,
	} {
		for _, method := range []string{"GET", "POST"} {
			r := httptest.NewRequest(method, "/?"+q, nil)
			if method == "POST" {
				r = httptest.NewRequest(method, "/", strings.NewReader(q))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if got := strings.TrimSpace(fmt.Sprint(w.Code, " ", w.Body)); !strings.HasPrefix(got, want) {
				t.Errorf("%s %q: %s, want %s", method, q, got, want)
			}
		}
	}
}

// What a type reads can differ from what it writes, and the generated files
// said of the request what holds for the response.
func TestTypesWithHalfOfTheTextMethods(t *testing.T) {
	type both struct {
		Shade tint         `json:"shade" validate:"oneof=1 2" example:"1"`
		Mood  mood         `json:"mood" example:"calm"`
		Yes   bool         `json:"yes" example:"1"`
		Key   map[tint]int `json:"key"`
		Named map[mood]int `json:"named"`
	}
	type box struct {
		Both both `json:"both"`
	}
	app := aemeath.New()
	aemeath.POST(app, "/", func(_ *aemeath.Ctx, in box) (box, error) { return in, nil })

	if code, got := askJSON(t, app, "POST", "/", `{"both":{"shade":1,"mood":"abc","key":{"2":1},"named":{"xy":1}}}`); code != 200 ||
		got != `{"both":{"shade":"red","mood":3,"yes":false,"key":{"red":1},"named":{"2":1}}}` {
		t.Errorf("%d %s", code, got)
	}
	for _, body := range []string{`{"both":{"shade":"red"}}`, `{"both":{"mood":3}}`} {
		if code, _ := askJSON(t, app, "POST", "/", body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	zod := app.ZodSchemas()
	contains(t, "schemas.ts", zod, "shade: z.union([z.literal(1), z.literal(2)])", "mood: z.string()", "named: z.record(z.string(), ")
	contains(t, "schemas.ts", zod, "shade: z.string(),", "mood: z.number().int(),", "key: z.record(z.string(), ")
	contains(t, "client.ts", app.TypeScriptClient(), "shade?: 1 | 2 | null | undefined", "mood?: string", "shade: string;", "mood: number;")
	doc, err := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, "openapi.json", string(doc), `"mood":{"example":"calm","nullable":true,"type":"string"}`, `"yes":{"example":true,`, `"mood":{"example":4,"format":"int64","type":"integer"}`, `"shade":{"enum":[1,2,null],"example":1,`, `"shade":{"example":"red","type":"string"}`)
}
