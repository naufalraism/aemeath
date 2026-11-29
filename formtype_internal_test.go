package aemeath

import (
	"log/slog"
	"mime/multipart"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A form field must be a type a text value (or, for a slice, several) can
// fill, or a file. A map or a struct was accepted at registration, and then
// every request that sent the field got 400 "invalid value".
func TestAFormFieldOfAnUnsupportedTypeIsRefused(t *testing.T) {
	register := func(typ reflect.Type) string {
		return panicMessage(func() { prepareInput(typ, "POST", "/x", slog.Default()) })
	}
	type Point struct{ X, Y int }
	for _, ft := range []reflect.Type{
		reflect.TypeFor[map[string]string](),
		reflect.TypeFor[Point](),
		reflect.TypeFor[[]byte](),
		reflect.TypeFor[[][]string](),
		reflect.TypeFor[complex64](),
	} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "F", Type: ft, Tag: `form:"f"`}})
		if msg := register(typ); !strings.Contains(msg, ".F") || !strings.Contains(msg, ft.String()) {
			t.Errorf("form field of %s: panic %q, want one naming the field and its type", ft, msg)
		}
	}
	for _, ft := range []reflect.Type{
		reflect.TypeFor[string](),
		reflect.TypeFor[*int](),
		reflect.TypeFor[[]string](),
		reflect.TypeFor[*[]int](),
		reflect.TypeFor[time.Time](),
		reflect.TypeFor[bool](),
		reflect.TypeFor[*multipart.FileHeader](),
		reflect.TypeFor[[]*multipart.FileHeader](),
	} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "F", Type: ft, Tag: `form:"f"`}})
		if msg := register(typ); msg != "" {
			t.Errorf("form field of %s refused: %s", ft, msg)
		}
	}
}
