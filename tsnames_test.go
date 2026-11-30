package aemeath_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/tsnames"
)

// A Go type named like something the generated code uses (Record, Blob,
// Promise, RequestInput, ...) became `export interface Record`, which
// shadows TypeScript's own: client.ts did not compile ("Record is not
// generic"). Such types get another name.
func TestGoTypesDoNotShadowNamesTheClientUses(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/x", func(_ *aemeath.Ctx, in tsnames.In) (tsnames.Record, error) { return tsnames.Record{}, nil })
	for file, src := range map[string]string{"client.ts": app.TypeScriptClient(), "schemas.ts": app.ZodSchemas()} {
		for _, name := range []string{"Record", "Blob", "Promise", "RequestInput", "Array", "Error", "FormData", "Output"} {
			if strings.Contains(src, "export interface "+name+" ") {
				t.Errorf("%s declares interface %s, shadowing the one the code uses", file, name)
			}
		}
		if !strings.Contains(src, "export interface Record2 ") {
			t.Errorf("%s: want the Go type Record renamed to Record2", file)
		}
	}
}
