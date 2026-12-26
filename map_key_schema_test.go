package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

// The Zod schema of a map[int]string accepted {"a": "x"}, a 400 on the server.
func TestIntegerMapKeysInSchemas(t *testing.T) {
	type stock struct {
		ByID    map[int]string    `json:"byId"`
		ByCount map[uint8]string  `json:"byCount"`
		ByName  map[string]string `json:"byName"`
		ByShade map[shade]string  `json:"byShade"`
	}
	app := aemeath.New()
	aemeath.POST(app, "/stock", func(*aemeath.Ctx, stock) (bool, error) { return true, nil })
	for body, want := range map[string]int{`{"byId":{"-1":"x"}}`: 200, `{"byId":{"a":"x"}}`: 400, `{"byCount":{"-1":"x"}}`: 400, `{"byShade":{"red":"x"}}`: 200} {
		if code, got := askJSON(t, app, "POST", "/stock", body); code != want {
			t.Errorf("%s: %d %s, want %d", body, code, got, want)
		}
	}
	contains(t, "schemas.ts", app.ZodSchemas(),
		`  byId: z.record(z.string().regex(/^[-+]?\d+$/), z.string())`, `  byCount: z.record(z.string().regex(/^\d+$/), z.string())`,
		"  byName: z.record(z.string(), z.string())", "  byShade: z.record(z.string(), z.string())")
}
