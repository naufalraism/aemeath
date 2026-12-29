package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type (
	roundA []roundB
	roundB map[string]roundA
	roundC struct {
		Next *roundD `json:"next"`
	}
	roundD []map[string]roundC
	roundP *roundP
	roundO **roundS
	roundS []*roundO // fine: a list
	roundQ []*roundR
	roundR [1]map[int]roundQ
)

// Lists and maps that hold each other, without a struct between them, ended
// the program at startup with a stack overflow, which nothing can recover.
func TestTypesThatHoldEachOther(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/x", func(_ *aemeath.Ctx, in struct {
		A roundA   `json:"a"`
		B []roundB `json:"b"`
		C roundC   `json:"c"`
		D roundD   `json:"d"`
		Q roundQ   `json:"q"`
	}) (struct {
		A roundA   `json:"a"`
		B []roundB `json:"b"`
		Q []roundR `json:"q"`
	}, error) {
		return struct {
			A roundA   `json:"a"`
			B []roundB `json:"b"`
			Q []roundR `json:"q"`
		}{A: in.A, B: in.B}, nil
	})
	aemeath.POST(app, "/a", func(_ *aemeath.Ctx, in roundA) (roundB, error) { return roundB{"in": in}, nil })
	for path, bodies := range map[string][2]string{
		"/x": {`{"a":[{"k":[{}]}],"b":[{"k":[]}],"c":{"next":[{"k":{"next":null}}]}}`, `{"a":[{"k":[{}]}],"b":[{"k":[]}],"q":[]}`},
		"/a": {`[{"k":[{"l":[]}]}]`, `{"in":[{"k":[{"l":[]}]}]}`},
	} {
		r := httptest.NewRequest("POST", path, strings.NewReader(bodies[0]))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != bodies[1] {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	aemeath.POST(app, "/s", func(_ *aemeath.Ctx, in roundS) (roundO, error) { return nil, nil })
	for i, register := range []func(){
		func() { aemeath.POST(app, "/p1", func(*aemeath.Ctx, roundP) (string, error) { return "", nil }) },
		func() {
			aemeath.POST(app, "/p2", func(*aemeath.Ctx, struct{ A []roundP }) (string, error) { return "", nil })
		},
		func() {
			aemeath.GET(app, "/p3", func(*aemeath.Ctx, struct{}) (map[string]roundP, error) { return nil, nil })
		},
	} {
		if got := refusal(register); !strings.Contains(got, "a pointer that leads back to itself") {
			t.Errorf("%d: %q", i, got)
		}
	}
	if app.TypeScriptClient() == "" || app.ZodSchemas() == "" || app.OpenAPI(aemeath.Info{}) == nil {
		t.Error("nothing is generated")
	}
}
