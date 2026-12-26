package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type badgeOwner struct {
	Badge badge       `json:"badge"`
	Boss  *badgeOwner `json:"boss"`
}

type badgeWall struct {
	Main badgeOwner            `json:"main"`
	All  map[string]badgeOwner `json:"all"`
}

type badgeOK struct {
	ByName map[string]*badge      `json:"byName"`
	Lists  map[string][]badge     `json:"lists"`
	Owners map[string]*badgeOwner `json:"owners"`
	Hidden map[string]badge       `json:"-"`
	Shades map[string]shade       `json:"shades"`
}

// encoding/json cannot call MarshalText of a *badge on a map value, so the
// response had {"Color": ...} where every generator says string.
func TestMapsOfPointerMarshalersPanic(t *testing.T) {
	app := aemeath.New()
	const want = "MarshalText or MarshalJSON has a pointer receiver"
	contains(t, "map of badge", panicText(func() {
		aemeath.GET(app, "/a", func(*aemeath.Ctx, struct{}) (map[string]badge, error) { return nil, nil })
	}), want, "map[string]*badge")
	contains(t, "a struct seen before, now in a map", panicText(func() {
		aemeath.GET(app, "/b", func(*aemeath.Ctx, struct{}) ([]badgeWall, error) { return nil, nil })
	}), want)
	b := badge{"red", "star"}
	aemeath.GET(app, "/ok", func(*aemeath.Ctx, struct{}) (badgeOK, error) {
		return badgeOK{ByName: map[string]*badge{"a": &b}, Lists: map[string][]badge{"a": {b}}, Owners: map[string]*badgeOwner{"a": {Badge: b}}}, nil
	})
	if _, got := askJSON(t, app, "GET", "/ok", ""); got != `{"byName":{"a":"red-star"},"lists":{"a":["red-star"]},"owners":{"a":{"badge":"red-star","boss":null}},"shades":{}}` {
		t.Error(got)
	}
	// Reading one is fine.
	aemeath.POST(app, "/in", func(*aemeath.Ctx, struct {
		M map[string]shade `json:"m"`
	}) (bool, error) {
		return true, nil
	})
}
