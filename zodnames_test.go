package aemeath_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type FooBody struct {
	A string `json:"a"`
}

type fooIn struct {
	B FooBody `json:"b"`
}

type BarQuery struct {
	C string `json:"c"`
}

type barIn struct {
	Q BarQuery `json:"q"`
}

// The schema of a type is <Type>Schema and that of an operation's body
// <operation>BodySchema: a type FooBody and an operation named "Foo" both
// produced `const FooBodySchema` ("Cannot redeclare", TS2451).
func TestZodSchemaNamesAreUnique(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/z", func(_ *aemeath.Ctx, in fooIn) (string, error) { return "", nil }, aemeath.OperationID("Foo"))
	// BarQuery does not clash with operation "Bar": it has no query part.
	aemeath.POST(app, "/a", func(_ *aemeath.Ctx, in barIn) (string, error) { return "", nil }, aemeath.OperationID("Bar"))
	aemeath.POST(app, "/b", func(_ *aemeath.Ctx, in barIn) (string, error) { return "", nil }, aemeath.OperationID("Bar"))
	zod := app.ZodSchemas()
	if n := strings.Count(zod, "export const FooBodySchema"); n != 1 {
		t.Errorf("FooBodySchema declared %d times:\n%s", n, zod)
	}
	if !strings.Contains(zod, "export const Foo2BodySchema = z.object({") {
		t.Errorf("want the operation's body schema renamed to Foo2BodySchema:\n%s", zod)
	}
	for _, want := range []string{"export const BarBodySchema = ", "export const Bar2BodySchema = "} {
		if !strings.Contains(zod, want) {
			t.Errorf("missing %s (two operations named Bar)", want)
		}
	}
}
