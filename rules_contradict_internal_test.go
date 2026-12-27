package aemeath

import (
	"reflect"
	"strings"
	"testing"
)

// Rules that no value can satisfy together made the field invalid for every
// request that sent it. They are refused at registration, like a rule that
// makes no sense for the field's type.
func TestRulesNoValueCanSatisfyAreRefused(t *testing.T) {
	for _, tc := range []struct {
		typ reflect.Type
		tag string
	}{
		{reflect.TypeFor[string](), "min=10,max=5"},
		{reflect.TypeFor[[]int](), "min=3,max=2"},
		{reflect.TypeFor[string](), "len=3,min=5"},
		{reflect.TypeFor[string](), "len=8,max=5"},
		{reflect.TypeFor[int](), "gt=10,lt=5"},
		{reflect.TypeFor[int](), "gt=5,lt=5"},
		{reflect.TypeFor[int](), "gte=5,lt=5"},
		{reflect.TypeFor[int](), "min=7,max=3"},
		{reflect.TypeFor[float64](), "gt=1.5,lte=1.5"},
		{reflect.TypeFor[int](), "oneof=1 2 3,min=10"},
		{reflect.TypeFor[string](), "oneof=a bb,min=3"},
		{reflect.TypeFor[int](), "gt=5,min=5,max=5"}, // min must not soften gt, whatever the order
		{reflect.TypeFor[int](), "lt=5,max=5,min=5"},
		{reflect.TypeFor[int](), "gte=5,gt=5,lte=5"},
	} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "F", Type: tc.typ, Tag: reflect.StructTag(`json:"f" validate:"` + tc.tag + `"`)}})
		msg := panicMessage(func() { parseRules(typ, typ.Field(0)) })
		if !strings.Contains(msg, "no value") {
			t.Errorf("%s validate:%q: panic %q, want one saying no value can pass", tc.typ, tc.tag, msg)
		}
	}
	for _, tc := range []struct {
		typ reflect.Type
		tag string
	}{
		{reflect.TypeFor[string](), "min=3,max=3"},
		{reflect.TypeFor[int](), "gte=5,lte=5"},
		{reflect.TypeFor[int](), "gt=4,lt=6"},
		{reflect.TypeFor[string](), "len=3,min=3,max=5"},
		{reflect.TypeFor[int](), "oneof=1 20,min=10"},
		{reflect.TypeFor[string](), "oneof=a bbb,min=3"},
		{reflect.TypeFor[float64](), "gt=1.5,lt=1.6"},
		{reflect.TypeFor[int64](), "gt=9007199254740992,max=9007199254740993"}, // one number, which float64 cannot tell from the bound
	} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "F", Type: tc.typ, Tag: reflect.StructTag(`json:"f" validate:"` + tc.tag + `"`)}})
		if msg := panicMessage(func() { parseRules(typ, typ.Field(0)) }); msg != "" {
			t.Errorf("%s validate:%q refused: %s", tc.typ, tc.tag, msg)
		}
	}
}
