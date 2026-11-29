package aemeath

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A path, query, header or cookie field must be a type a single text value
// can fill. A map or a struct without UnmarshalText was accepted at
// registration, and then every request that sent the parameter got 400
// "invalid value": a bug in the code, reported as the client's fault.
func TestAParameterFieldOfAnUnsupportedTypeIsRefused(t *testing.T) {
	type Point struct{ X, Y int }
	register := func(typ reflect.Type) string {
		return panicMessage(func() { prepareInput(typ, "GET", "/x/{id}", slog.Default()) })
	}
	for _, tc := range []struct {
		typ reflect.Type
		tag string
	}{
		{reflect.TypeFor[map[string]string](), `query:"f"`},
		{reflect.TypeFor[Point](), `query:"p"`},
		{reflect.TypeFor[[]int](), `header:"X-Ids"`},
		{reflect.TypeFor[[]byte](), `query:"b"`},
		{reflect.TypeFor[[][]string](), `query:"nested"`},
		{reflect.TypeFor[chan int](), `cookie:"c"`},
		{reflect.TypeFor[*Point](), `path:"id"`},
		{reflect.TypeFor[complex128](), `query:"z"`},
	} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "F", Type: tc.typ, Tag: reflect.StructTag(tc.tag)}})
		if msg := register(typ); !strings.Contains(msg, ".F") || !strings.Contains(msg, tc.typ.String()) {
			t.Errorf("%s with %s: panic %q, want one naming the field and its type", tc.typ, tc.tag, msg)
		}
	}
	for _, tc := range []struct {
		typ reflect.Type
		tag string
	}{
		{reflect.TypeFor[string](), `path:"id"`},
		{reflect.TypeFor[*int64](), `query:"n"`},
		{reflect.TypeFor[[]string](), `query:"tag"`},
		{reflect.TypeFor[[]*int](), `query:"n"`},
		{reflect.TypeFor[time.Time](), `query:"since"`},
		{reflect.TypeFor[*time.Time](), `header:"If-Modified-Since"`},
		{reflect.TypeFor[[]time.Time](), `query:"at"`},
		{reflect.TypeFor[bool](), `cookie:"dark"`},
		{reflect.TypeFor[float32](), `query:"f"`},
		{reflect.TypeFor[uint8](), `query:"u"`},
	} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "F", Type: tc.typ, Tag: reflect.StructTag(tc.tag)}})
		if msg := register(typ); msg != "" {
			t.Errorf("%s with %s refused: %s", tc.typ, tc.tag, msg)
		}
	}
}
