package aemeath

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// Exact answers of the validator in cases no other test looked at.

func sendTo[In any](t *testing.T, contentType, target, body string) (int, string) {
	t.Helper()
	app := New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	POST(app, "/{id}", func(c *Ctx, in In) (int, error) { return 0, nil })
	r := httptest.NewRequest("POST", "/1"+target, strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

type exactText struct {
	A string `validate:"required"`
}

func (e exactText) MarshalText() ([]byte, error)  { return []byte(e.A), nil }
func (e *exactText) UnmarshalText(b []byte) error { e.A = string(b); return nil }

type exactKey int

func (k exactKey) MarshalText() ([]byte, error) {
	if k == 7 {
		return nil, errors.New("no text")
	}
	return []byte("k" + string(rune('0'+int(k)))), nil
}

func (k *exactKey) UnmarshalText(b []byte) error { *k = exactKey(b[len(b)-1] - '0'); return nil }

type exactItem struct {
	N string `json:"n" validate:"min=2"`
}

// A key of the body is never a parameter, a form field or a skipped field of
// that name.
func TestAKeyOfTheBodyBelongsToFieldsOfTheBodyOnly(t *testing.T) {
	type in struct {
		Q string `query:"q" validate:"min=3"`
		S string `json:"-" validate:"min=3"`
		N string `json:"n" validate:"min=1"`
	}
	for body, want := range map[string]int{
		`{"n":"x","Q":"","q":"","S":"","-":"","":""}`: 200,
		`{"n":"","Q":"","":"","q":""}`:                422,
	} {
		code, text := sendTo[in](t, "application/json", "?x=1", body)
		if code != want || strings.Contains(text, `"q"`) || strings.Contains(text, `"S"`) {
			t.Errorf("%s: %d %s", body, code, text)
		}
	}
	app := New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	POST(app, "/form", func(c *Ctx, in struct {
		F string `form:"f"`
	}) (int, error) {
		c.Sent("F")
		return 0, nil
	})
	POST(app, "/query", func(c *Ctx, in struct {
		Q string `query:"q"`
		N string `json:"n"`
	}) (int, error) {
		c.Sent("Q")
		return 0, nil
	})
	POST(app, "/skipped", func(c *Ctx, in struct {
		S string `json:"-"`
		N string `json:"n"`
	}) (int, error) {
		c.Sent("S")
		return 0, nil
	})
	for path, ct := range map[string]string{"/form": "application/x-www-form-urlencoded", "/query": "application/json", "/skipped": "application/json"} {
		r := httptest.NewRequest("POST", path, strings.NewReader(map[bool]string{true: "f=1", false: "{}"}[path == "/form"]))
		r.Header.Set("Content-Type", ct)
		if msg := panicMessage(func() { app.ServeHTTP(httptest.NewRecorder(), r) }); !strings.Contains(msg, "Sent") {
			t.Errorf("%s: %q", path, msg)
		}
	}
}

func TestAFormFieldThatJSONSkips(t *testing.T) {
	type in struct {
		F string `form:"f" json:"-" validate:"required,min=2"`
	}
	for body, want := range map[string]int{"f=ab": 200, "f=a": 422, "": 422} {
		if code, text := sendTo[in](t, "application/x-www-form-urlencoded", "", body); code != want {
			t.Errorf("%q: %d %s, want %d", body, code, text, want)
		}
	}
}

type ExactMid struct{ *exactHidden }
type exactHidden struct {
	X string `json:"x"`
}

func TestAHiddenPointerFurtherDownIsRefused(t *testing.T) {
	type in struct {
		Y string `json:"y"`
		ExactMid
	}
	if msg := panicMessage(func() { sendTo[in](t, "application/json", "", "{}") }); !strings.Contains(msg, "exactHidden") {
		t.Errorf("%q", msg)
	}
}

// The rules inside a type that travels as text are its own business.
func TestRulesInsideATextTypeDoNotCount(t *testing.T) {
	type in struct {
		T exactText `json:"t"`
	}
	if code, text := sendTo[in](t, "application/json", "", `{}`); code != 200 {
		t.Errorf("%d %s", code, text)
	}
	if code, text := sendTo[in](t, "application/json", "", `{"t":""}`); code != 200 {
		t.Errorf("%d %s", code, text)
	}
}

type exactRaw string

func (exactRaw) MarshalJSON() ([]byte, error) { return []byte("1"), nil }

type exactWord string

func (w exactWord) MarshalText() ([]byte, error)  { return []byte(w), nil }
func (w *exactWord) UnmarshalText(b []byte) error { *w = exactWord(b); return nil }

func TestWhatTravels(t *testing.T) {
	for typ, want := range map[reflect.Type]kindClass{
		reflect.TypeFor[string]():       kindString,
		reflect.TypeFor[**string]():     kindString,
		reflect.TypeFor[exactRaw]():     kindOther,
		reflect.TypeFor[**exactRaw]():   kindOther,
		reflect.TypeFor[exactWord]():    kindString,
		reflect.TypeFor[**exactWord]():  kindString,
		reflect.TypeFor[exactKey]():     kindOther,
		reflect.TypeFor[**exactKey]():   kindOther,
		reflect.TypeFor[json.Number]():  kindOther,
		reflect.TypeFor[*json.Number](): kindOther,
		reflect.TypeFor[[]int]():        kindList,
		reflect.TypeFor[*int]():         kindNumber,
	} {
		if got := wireClass(typ); got != want {
			t.Errorf("%s: %v, want %v", typ, got, want)
		}
	}
}

// How a tag is read, and what a wrong one is told.
func TestReadingTheValidateTag(t *testing.T) {
	read := func(typ reflect.Type, tag string) (required bool, rules []rule, msg string) {
		st := reflect.StructOf([]reflect.StructField{{Name: "F", Type: typ, Tag: reflect.StructTag(`json:"f" validate:"` + tag + `"`)}})
		msg = panicMessage(func() { required, rules = parseRules(st, st.Field(0)) })
		return
	}
	text, number := reflect.TypeFor[string](), reflect.TypeFor[float64]()
	for _, c := range []struct {
		typ      reflect.Type
		tag      string
		required bool
		rules    int
		msg      string
	}{
		{text, "", false, 0, ""}, {text, "-", false, 0, ""}, {text, "required,,min=3 , ,", true, 1, ""}, {text, ",", false, 0, ""},
		{number, "min=Inf", false, 0, "must be a number"}, {number, "max=-inf", false, 0, "must be a number"}, {number, "min=NaN", false, 0, "must be a number"}, {number, "min=x", false, 0, "must be a number"},
		{number, "gt=Inf", false, 0, "must be a number"}, {number, "lt=NaN", false, 0, "must be a number"}, {number, "gte=x", false, 0, "must be a number"},
		{text, "min=-1", false, 0, "non-negative"}, {text, "min=1.5", false, 0, "non-negative"}, {text, "min=0", false, 1, ""}, {number, "min=-1.5", false, 1, ""},
		{number, "email", false, 0, "only supported on strings"}, {text, "gt=1", false, 0, "only supported on numbers"}, {reflect.TypeFor[bool](), "min=1", false, 0, "only supported on"},
		{text, "min", false, 0, "needs a value"}, {text, "min=", false, 0, "needs a value"}, {text, "oneof=", false, 0, "needs a value"},
		{text, "oneof=a,min=5,max=2", false, 0, "the lower bound is not below the upper one"},
		{text, "oneof=a,min=5", false, 0, "every oneof value breaks another rule"},
	} {
		required, rules, msg := read(c.typ, c.tag)
		if required != c.required || len(rules) != c.rules || (msg == "") != (c.msg == "") || !strings.Contains(msg, c.msg) {
			t.Errorf("%s %q: %v, %d rules, %q; want %v, %d, %q", c.typ, c.tag, required, len(rules), msg, c.required, c.rules, c.msg)
		}
	}
}

// A text of 4 KB still gets every error, one byte more only the first.
func TestWhereATextIsTooLongForItsPattern(t *testing.T) {
	type in struct {
		T string `json:"t" validate:"max=10,pattern=^b*$"`
	}
	for n, want := range map[int]int{11: 2, 4096: 2, 4097: 1} {
		_, text := sendTo[in](t, "application/json", "", `{"t":"`+strings.Repeat("a", n)+`"}`)
		if got := strings.Count(text, `"rule"`); got != want {
			t.Errorf("%d bytes: %d errors, want %d", n, got, want)
		}
	}
}

func TestNaNAndOneof(t *testing.T) {
	type in struct {
		F float64 `query:"f" validate:"oneof=1 2"`
		G float64 `query:"g" validate:"max=3"`
	}
	code, text := sendTo[in](t, "application/json", "?f=NaN&g=NaN", "{}")
	if code == 200 {
		t.Errorf("%d %s", code, text)
	}
	r := rule{name: "oneof", arg: "1 2", set: []string{"1", "2"}, nums: []float64{1, 2}}
	if msg := r.checkNumber(nanValue()); !strings.Contains(msg, "one of") {
		t.Errorf("oneof: %q", msg)
	}
	if msg := (rule{name: "max", num: 3}).checkNumber(nanValue()); msg != "must be a number" {
		t.Errorf("max: %q", msg)
	}
}

func nanValue() float64 { var z float64; return z / z }

// encoding/json takes "NAME" for a field "name" too. The exact key says that
// a value was sent, and the other one makes it nil: nothing to check.
func TestTheSameKeyInTwoSpellings(t *testing.T) {
	type in struct {
		Name *string    `json:"name" validate:"min=2"`
		Item *exactItem `json:"item"`
	}
	for _, body := range []string{`{"name":"x","NAME":null}`, `{"name":"","Name":null}`, `{"item":{"n":"x"},"ITEM":null}`, `{"NAME":null,"name":"ok"}`} {
		if code, text := sendTo[in](t, "application/json", "", body); code != 200 && code != 422 || strings.Contains(text, "internal") {
			t.Errorf("%s: %d %s", body, code, text)
		}
	}
}

// Every entry of a map is looked at, also when all of them have a value.
func TestTheSecondEntryOfAMapIsChecked(t *testing.T) {
	type in struct {
		M map[string]exactItem   `json:"m"`
		K map[exactKey]exactItem `json:"k"`
		L []exactItem            `json:"l"`
		P *exactItem             `json:"p"`
	}
	for body, want := range map[string]string{
		`{"m":{"a":{"n":"ok"},"b":{"n":"x"},"c":{"n":"ok"}}}`: `"m[b].n"`,
		`{"m":{"a":{"n":"ok"},"b":{"n":"ok"},"c":{"n":""}}}`:  `"m[c].n"`,
		`{"l":[{"n":"ok"},{"n":"ok"},{"n":"x"}]}`:             `"l[2].n"`,
		`{"l":[{"n":"ok"},{"n":""}]}`:                         `"l[1].n"`,
		`{"k":{"3":{"n":"ok"},"4":{"n":"x"}}}`:                `"k[k4].n"`,
		`{"k":{"7":{"n":"x"}}}`:                               `"k[7].n"`, // a key without a text is named by its number
		`{"p":{"n":"x"}}`:                                     `"p.n"`,
	} {
		if code, text := sendTo[in](t, "application/json", "", body); code != 422 || !strings.Contains(text, want) || strings.Count(text, `"rule"`) != 1 {
			t.Errorf("%s: %d %s, want %s", body, code, text, want)
		}
	}
	if code, text := sendTo[in](t, "application/json", "", `{"p":null,"m":null,"l":[]}`); code != 200 {
		t.Errorf("%d %s", code, text)
	}
}

// Which types have to be sent because something inside is required.
func TestWhichTypesNeedAValue(t *testing.T) {
	type req struct {
		X string `validate:"required"`
	}
	type free struct{ X string }
	type deep struct{ In struct{ R req } }
	type twice struct{ A, B free }
	type twiceDeep struct {
		A, B twice
		C    [2]free
	}
	for typ, want := range map[reflect.Type]bool{
		reflect.TypeFor[req](): true, reflect.TypeFor[free](): false, reflect.TypeFor[deep](): true, reflect.TypeFor[twice](): false, reflect.TypeFor[twiceDeep](): false,
		reflect.TypeFor[*req](): false, reflect.TypeFor[[]req](): false, reflect.TypeFor[[2]req](): true, reflect.TypeFor[[0]req](): false, reflect.TypeFor[[2][0]req](): false,
		reflect.TypeFor[[2][3]req](): true, reflect.TypeFor[exactText](): false, reflect.TypeFor[string](): false, reflect.TypeFor[map[string]req](): false,
	} {
		if got := typeNeedsValue(typ); got != want {
			t.Errorf("%s: %v", typ, got)
		}
	}
	for typ, want := range map[reflect.Type]int{reflect.TypeFor[[3]req](): 3, reflect.TypeFor[[3]free](): 0, reflect.TypeFor[[]req](): 0, reflect.TypeFor[req](): 0} {
		if got := neededItems(typ, true); got != want {
			t.Errorf("%s: %d items", typ, got)
		}
		if got := neededItems(typ, false); got != 0 {
			t.Errorf("%s in a response: %d items", typ, got)
		}
	}
}
