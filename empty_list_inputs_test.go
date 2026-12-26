package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type listFilter struct {
	Tags []string `query:"tag" validate:"min=2"`
	IDs  []int    `query:"id" validate:"required"`
	Free []string `query:"free"`
}

// A query or form without values for a list sends nothing, which an optional
// list allows, but its Zod schema refused [] when the list had a rule.
func TestSchemasAcceptAnEmptyListThatIsNotSent(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/list", func(*aemeath.Ctx, listFilter) (bool, error) { return true, nil })
	aemeath.POST(app, "/body", func(*aemeath.Ctx, struct {
		Tags []string `json:"tags" validate:"min=2"`
	}) (bool, error) {
		return true, nil
	})
	if code, _ := askJSON(t, app, "GET", "/list?id=1", ""); code != 200 {
		t.Errorf("without tags: %d", code)
	}
	if code, _ := askJSON(t, app, "POST", "/body", `{"tags":[]}`); code != 422 {
		t.Errorf("in JSON [] is a value: %d", code)
	}
	contains(t, "schemas.ts", app.ZodSchemas(),
		"  tag: z.array(z.string()).min(2).or(z.tuple([])).nullable().optional(),", "  id: z.array(z.number().int()).min(1),",
		"  free: z.array(z.string()).nullable().optional(),", "  tags: z.array(z.string()).min(2).nullable().optional(),")
}
