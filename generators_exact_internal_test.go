package aemeath

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type quotedOwnText string

func (quotedOwnText) MarshalText() ([]byte, error) { return nil, nil }

type quotedOwnJSON string

func (quotedOwnJSON) MarshalJSON() ([]byte, error) { return nil, nil }

type quotedPointer *string

func TestTheStringOptionOnText(t *testing.T) {
	type fields struct {
		Text    string        `json:"a,string"`
		Pointer *string       `json:"b,string"`
		Named   quotedPointer `json:"c,string"`
		Plain   string        `json:"d"`
		Number  json.Number   `json:"e,string"`
		Own     quotedOwnText `json:"f,string"`
		OwnJSON quotedOwnJSON `json:"g,string"`
		List    []string      `json:"h,string"` //nolint:staticcheck // json v1 ignores it here
		Twice   **string      `json:"i,string"` //nolint:staticcheck // json v1 ignores it here
	}
	want := []bool{true, true, jsonV2, false, false, false, false, false, false}
	for i, f := range reflect.VisibleFields(reflect.TypeFor[fields]()) {
		if doubleQuoted(f) != want[i] {
			t.Errorf("%s: %v", f.Name, !want[i])
		}
	}
}

type goneWriter struct{ *httptest.ResponseRecorder }

var errGone = errors.New("gone")

func (goneWriter) Write([]byte) (int, error)       { return 0, errGone }
func (goneWriter) WriteString(string) (int, error) { return 0, errGone }

// A page that could not be sent is an error of the request, which the logs and
// the traces show, not a success.
func TestTheGeneratedPagesReportAFailedWrite(t *testing.T) {
	app := New()
	var got error
	app.Use(func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error { got = next(c); return nil }
	})
	app.EnableDocs(Info{})
	app.EnableClient()
	for _, path := range []string{"/openapi.json", "/docs", "/client.ts", "/schemas.ts", "/hooks.ts"} {
		got = nil
		app.ServeHTTP(goneWriter{httptest.NewRecorder()}, httptest.NewRequest("GET", path, nil))
		if !errors.Is(got, errGone) {
			t.Errorf("%s: %v", path, got)
		}
	}
}

// client.ts is written once, not for every visitor, and again when a route is
// added.
func TestTheClientFileIsKept(t *testing.T) {
	app := New()
	app.EnableClient()
	GET(app, "/one", func(*Ctx, struct{}) (Info, error) { return Info{}, nil })
	get := func() string {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/client.ts", nil))
		return w.Body.String()
	}
	first := get()
	if n := testing.AllocsPerRun(20, func() { get() }); n > 60 {
		t.Errorf("%v allocations for a file that is ready", n)
	}
	GET(app, "/later", func(*Ctx, struct{}) (int, error) { return 0, nil })
	if get() == first {
		t.Error("a route added later is not in client.ts")
	}
}

// An answer has no value that is left out, also when a request with the type has.
func TestAnAnswerIsNeverEmpty(t *testing.T) {
	type both struct {
		N int `query:"n" json:"n,string"`
	}
	app := New()
	GET(app, "/", func(_ *Ctx, in both) (both, error) { return in, nil })
	if zod := app.ZodSchemas(); strings.Count(zod, `z.literal("")`) != 1 {
		t.Errorf("%s", zod)
	}
}

// A list has no fields that could be read from an address, so nothing of it
// is declared.
func TestAListAsTheInputOfAGet(t *testing.T) {
	type unread struct{ A string }
	app := New()
	GET(app, "/", func(_ *Ctx, _ []unread) (int, error) { return 1, nil })
	if ts := app.TypeScriptClient(); strings.Contains(ts, "nread") {
		t.Errorf("%s", ts)
	}
}
