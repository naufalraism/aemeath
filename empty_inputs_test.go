package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type searchIn struct {
	Email string  `query:"email" validate:"email"`
	Sort  string  `query:"sort" validate:"oneof=up down"`
	Must  string  `query:"must" validate:"required,oneof=a b"`
	Free  string  `query:"free"`
	Level int     `query:"level" validate:"oneof=1 2"`
	Lang  *string `header:"Accept-Language" validate:"len=2"`
	ID    string  `path:"id" validate:"uuid"`
}

// The server reads an empty query, header or form value as "not sent", since
// an HTML form always submits its empty inputs, but the Zod schema refused an
// optional email that was left empty.
func TestSchemasAcceptEmptyInputs(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/search/{id}", func(*aemeath.Ctx, searchIn) (bool, error) { return true, nil })
	aemeath.POST(app, "/json", func(_ *aemeath.Ctx, in struct {
		Email string `json:"email" validate:"email"`
	}) (bool, error) {
		return true, nil
	})
	zod := app.ZodSchemas()
	contains(t, "schemas.ts", zod,
		`"Invalid email address").or(z.literal("")).optional(),`,
		`  sort: z.enum(["up", "down"]).or(z.literal("")).optional(),`,
		`  must: z.enum(["a", "b"]),`,
		"  free: z.string().optional(),",
		"  level: z.union([z.literal(1), z.literal(2)]).optional(),",
		`  "Accept-Language": z.string().length(2).or(z.literal("")).nullable().optional(),`,
		`"Invalid UUID"),`,
		`"Invalid email address").nullable().optional(),`) // in JSON, "" is a value
	contains(t, "client.ts", app.TypeScriptClient(), `sort?: "up" | "down" | "" | undefined`, `must: "a" | "b"; `)
}
