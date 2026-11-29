package aemeath

import (
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

// An example that is not a value of the field's type (a word for a number, a
// number too big for a uint8) made /openapi.json contradict itself. Like a
// wrong `validate` rule, it is refused when the route is registered, in an
// input and in an output.
func TestAnExampleThatDoesNotFitItsFieldIsRefused(t *testing.T) {
	for _, tc := range []struct {
		typ reflect.Type
		tag string
	}{
		{reflect.TypeFor[int](), `json:"a" example:"abc"`},
		{reflect.TypeFor[int](), `json:"a" example:"1.5"`},
		{reflect.TypeFor[uint8](), `json:"a" example:"300"`},
		{reflect.TypeFor[int8](), `json:"a" example:"-129"`},
		{reflect.TypeFor[bool](), `json:"a" example:"maybe"`},
		{reflect.TypeFor[[]int](), `json:"a" example:"[1,\"x\"]"`},
		{reflect.TypeFor[int64](), `json:"a,string" example:"five"`},
		{reflect.TypeFor[float32](), `json:"a" example:"1e40"`},
		{reflect.TypeFor[float64](), `json:"a" example:"NaN"`},
		{reflect.TypeFor[float64](), `json:"a" example:"-Inf"`},
	} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "A", Type: tc.typ, Tag: reflect.StructTag(tc.tag)}})
		in := panicMessage(func() { prepareInput(typ, "POST", "/x", slog.Default()) })
		out := panicMessage(func() { checkJSONNames(typ, map[reflect.Type]bool{}) })
		for where, msg := range map[string]string{"input": in, "output": out} {
			if !strings.Contains(msg, "example") || !strings.Contains(msg, ".A") {
				t.Errorf("%s %s as %s: panic %q, want one naming the field and its example", tc.typ, tc.tag, where, msg)
			}
		}
	}
	// Examples that fit are accepted, nested ones too.
	type Inner struct {
		N uint8 `json:"n" example:"255"`
	}
	type Outer struct {
		In  []Inner `json:"in"`
		Q   int64   `json:"q,string" example:"-5"`
		F   float32 `json:"f" example:"1.5"`
		B   *bool   `json:"b" example:"false"`
		Raw any     `json:"raw" example:"anything"`
	}
	if msg := panicMessage(func() { prepareInput(reflect.TypeFor[Outer](), "POST", "/x", slog.Default()) }); msg != "" {
		t.Errorf("valid examples refused: %s", msg)
	}
	type BadInner struct {
		N uint8 `json:"n" example:"256"`
	}
	type BadOuter struct {
		In []BadInner `json:"in"`
	}
	if msg := panicMessage(func() { checkJSONNames(reflect.TypeFor[BadOuter](), map[reflect.Type]bool{}) }); !strings.Contains(msg, "BadInner.N") {
		t.Errorf("a wrong example in a nested struct: panic %q", msg)
	}
}

func panicMessage(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}
