package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type searchBox struct {
	Q    *string `query:"q" validate:"required"`
	Lang *string `header:"X-Lang" validate:"required"`
}

type tagForm struct {
	Tags *[]string `form:"tags" validate:"required"`
}

type noteBody struct {
	Note *string `json:"note" validate:"required"`
}

// Outside JSON an empty value is not sent, also behind a pointer: the server
// refused ?q= for a required *string, and the Zod schema accepted it.
func TestARequiredPointerOutsideJSONIsNotEmpty(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/search", func(*aemeath.Ctx, searchBox) (bool, error) { return true, nil })
	aemeath.POST(app, "/tags", func(*aemeath.Ctx, tagForm) (bool, error) { return true, nil })
	aemeath.POST(app, "/note", func(*aemeath.Ctx, noteBody) (bool, error) { return true, nil })
	if code, _ := askJSON(t, app, "GET", "/search?q=", ""); code != 422 {
		t.Errorf("?q=: %d", code)
	}
	if code, _ := askJSON(t, app, "POST", "/note", `{"note":""}`); code != 200 {
		t.Errorf(`{"note":""}: %d`, code)
	}
	contains(t, "schemas.ts", app.ZodSchemas(), "  q: z.string().min(1),", `  "X-Lang": z.string().min(1),`, "  tags: z.array(z.string()).min(1),", "  note: z.string(),")
}
