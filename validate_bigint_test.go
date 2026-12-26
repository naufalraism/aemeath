package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type bigInts struct {
	Max   int64  `json:"max,omitempty" validate:"max=9007199254740992"`
	Lt    int64  `json:"lt,omitempty" validate:"lt=9007199254740993"`
	OneOf int64  `json:"oneof,omitempty" validate:"oneof=9007199254740993 9007199254740995"`
	UMin  uint64 `json:"umin,omitempty" validate:"min=18446744073709551000"`
	Small int    `json:"small,omitempty" validate:"gte=1,lte=10"`
}

// Numbers were compared as float64, which holds integers exactly only up to
// 2^53: max=9007199254740992 let 9007199254740993 through, and an oneof list
// of large ids let a neighbouring id through. Integers are compared exactly.
func TestLargeIntegersAreValidatedExactly(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/x", func(c *aemeath.Ctx, in bigInts) (bigInts, error) { return in, nil })
	for body, want := range map[string]int{
		`{"max":9007199254740992}`:      200,
		`{"max":9007199254740993}`:      422,
		`{"lt":9007199254740992}`:       200,
		`{"lt":9007199254740993}`:       422,
		`{"oneof":9007199254740993}`:    200,
		`{"oneof":9007199254740994}`:    422,
		`{"umin":18446744073709551000}`: 200,
		`{"umin":18446744073709550999}`: 422,
		`{"small":5}`:                   200,
		`{"small":11}`:                  422,
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/x", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: %d, want %d (%s)", body, rec.Code, want, strings.TrimSpace(rec.Body.String()))
		}
	}
}
