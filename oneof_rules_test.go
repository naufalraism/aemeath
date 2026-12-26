package aemeath_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type oneofMixIn struct {
	After  string  `json:"after" validate:"oneof=a bbbbbb,max=5"`
	Before string  `json:"before" validate:"max=5,oneof=a bbbbbb"`
	Num    int     `json:"num" validate:"oneof=1 2 30,gte=2"`
	Frac   int     `json:"frac" validate:"oneof=1 2.5"` // an int is never 2.5
	Ptr    *string `json:"ptr" validate:"oneof=a bbbbbb,max=5"`
}

// oneof lists the values; other rules can only remove some of them. The
// generators wrote z.enum([...]).max(5), which does not compile (ZodEnum
// has no max), or dropped the rules written before oneof. They now list
// the values the server accepts, and nothing else.
func TestOneofWithOtherRules(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/o", func(_ *aemeath.Ctx, in oneofMixIn) (string, error) { return "", nil })
	b, _ := json.Marshal(app.OpenAPI(aemeath.Info{Title: "t"}))
	doc, zod, ts := string(b), app.ZodSchemas(), app.TypeScriptClient()
	for _, c := range []struct{ where, text, want string }{
		{"Zod", zod, `after: z.enum(["a"])`},
		{"Zod", zod, `before: z.enum(["a"])`},
		{"Zod", zod, `num: z.union([z.literal(2), z.literal(30)])`},
		{"Zod", zod, `frac: z.literal(1)`},
		{"Zod", zod, `ptr: z.enum(["a"])`},
		{"TypeScript", ts, `after?: "a" | null`},
		{"TypeScript", ts, `num?: 2 | 30 | null`},
		{"TypeScript", ts, `frac?: 1 | null`},
		{"OpenAPI", doc, `"after":{"enum":["a",null]`},
		{"OpenAPI", doc, `"num":{"enum":[2,30,null]`},
	} {
		if !strings.Contains(c.text, c.want) {
			t.Errorf("%s: missing %s", c.where, c.want)
		}
	}
	if strings.Contains(zod, "z.enum([\"a\", \"bbbbbb\"])") || strings.Contains(zod, ").max(5)") {
		t.Errorf("Zod still lists bbbbbb or chains max on the enum:\n%s", zod)
	}
}

type oneofNoneIn struct {
	Kind string `json:"kind" validate:"oneof=a b,email"`
}

// When every oneof value breaks another rule, no request can pass: refused
// at registration, as for bounds.
func TestOneofAllBrokenByAFormat(t *testing.T) {
	msg := func() (m string) {
		defer func() { m = fmt.Sprint(recover()) }()
		aemeath.POST(aemeath.New(), "/o", func(_ *aemeath.Ctx, _ oneofNoneIn) (string, error) { return "", nil })
		return ""
	}()
	if !strings.Contains(msg, "every oneof value breaks another rule") {
		t.Errorf("want a registration panic, got %q", msg)
	}
}
