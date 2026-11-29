package aemeath_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type oneofNumIn struct {
	Code int     `json:"code" validate:"oneof=007 +5 1e3 -2"`
	Big  int64   `json:"big" validate:"oneof=9007199254740993 1"`
	Rate float64 `json:"rate" validate:"oneof=.5 2.50 9007199254740993.5"`
}

// The client writes oneof numbers as TypeScript number literals. They were
// copied as written: "007" is an octal literal TypeScript refuses, "+5" is
// not a literal type, so client.ts did not compile.
func TestNumericOneofLiteralsInTheClient(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/n", func(_ *aemeath.Ctx, in oneofNumIn) (string, error) { return "", nil })
	ts := app.TypeScriptClient()
	for _, want := range []string{
		"code?: 7 | 5 | 1000 | -2 |",
		"big?: 9007199254740993 | 1 |", // exactly as validated, not rounded
		"rate?: 0.5 | 2.5 | 9007199254740993.5 |",
	} {
		if !strings.Contains(ts, want) {
			t.Errorf("not found: %q\n%s", want, ts)
		}
	}
}

type oneofInfIn struct {
	X float64 `query:"x" validate:"oneof=1 Inf"`
}

type oneofNaNIn struct {
	X float64 `query:"x" validate:"oneof=NaN"`
}

// Inf and NaN cannot be written in JSON or in a TypeScript literal, and are
// refused like they are for min, max, gt and lt.
func TestOneofRefusesInfAndNaN(t *testing.T) {
	for name, reg := range map[string]func(){
		"Inf": func() {
			aemeath.GET(aemeath.New(), "/x", func(_ *aemeath.Ctx, _ oneofInfIn) (string, error) { return "", nil })
		},
		"NaN": func() {
			aemeath.GET(aemeath.New(), "/x", func(_ *aemeath.Ctx, _ oneofNaNIn) (string, error) { return "", nil })
		},
	} {
		msg := func() (m string) {
			defer func() { m = fmt.Sprint(recover()) }()
			reg()
			return ""
		}()
		if !strings.Contains(msg, "must be a finite number") || !strings.Contains(msg, name) {
			t.Errorf("oneof with %s: want a registration panic naming it, got %q", name, msg)
		}
	}
}
