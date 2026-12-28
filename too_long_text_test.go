package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// A text that max or len refuses is not matched against a pattern as well: a
// megabyte took 7 seconds.
func TestTooLongTextIsNotMatched(t *testing.T) {
	type in struct {
		Max string `json:"max" validate:"max=500,pattern=(a|b|ab){1,200}c"`
		Len string `json:"len" validate:"email,len=4"`
	}
	app := aemeath.New()
	aemeath.POST(app, "/", func(*aemeath.Ctx, in) (string, error) { return "", nil })
	send := func(max, length string) *httptest.ResponseRecorder {
		return do(app, "POST", "/", `{"max":"`+max+`","len":"`+length+`"}`)
	}
	start := time.Now()
	w := send(strings.Repeat("ab", 500_000), strings.Repeat("é", 5000))
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	if w.Code != 422 || strings.Contains(w.Body.String(), "pattern") || strings.Contains(w.Body.String(), "email") || strings.Count(w.Body.String(), `"field"`) != 2 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	// A shorter one gets every error at once, as before.
	if w := send(strings.Repeat("d", 600), "yy"); strings.Count(w.Body.String(), `"field"`) != 4 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	// A long text that max allows is still matched.
	type long struct {
		T string `json:"t" validate:"max=9000,pattern=^a+$"`
	}
	aemeath.POST(app, "/long", func(*aemeath.Ctx, long) (string, error) { return "", nil })
	for _, n := range []int{5000, 8999} { // 8999 and the b: as long as may be
		if w := do(app, "POST", "/long", `{"t":"`+strings.Repeat("a", n)+`b"}`); w.Code != 422 || !strings.Contains(w.Body.String(), "pattern") {
			t.Errorf("a long text that does not match: %d %s", w.Code, w.Body)
		}
	}
}
