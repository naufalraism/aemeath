package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type badge struct{ Color, Icon string }

func (b *badge) MarshalText() ([]byte, error) { return []byte(b.Color + "-" + b.Icon), nil }

type profile struct {
	Badge  badge   `json:"badge"`
	Badges []badge `json:"badges"`
}

// With MarshalText on the pointer, encoding/json wrote {"Color":...} for a
// profile returned by value, although every generator says it is a string.
func TestMarshalTextOfAPointerIsUsed(t *testing.T) {
	app := aemeath.New()
	b := badge{"red", "star"}
	aemeath.GET(app, "/profile", func(*aemeath.Ctx, struct{}) (profile, error) { return profile{b, []badge{b}}, nil })
	aemeath.GET(app, "/badge", func(*aemeath.Ctx, struct{}) (badge, error) { return b, nil })
	aemeath.GET(app, "/any", func(*aemeath.Ctx, struct{}) (any, error) { return nil, nil })
	for path, want := range map[string]string{
		"/profile": `{"badge":"red-star","badges":["red-star"]}`,
		"/badge":   `"red-star"`,
		"/any":     "", // as before: nothing to send
	} {
		if _, got := askJSON(t, app, "GET", path, ""); got != want {
			t.Errorf("GET %s: %s, want %s", path, got, want)
		}
	}
	contains(t, "client.ts", app.TypeScriptClient(), "  badge: string;", "request<string>(opts, \"GET\", \"/badge\"")
}
