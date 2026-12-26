package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

type found struct {
	ID int `json:"id"`
}

// A handler that returns a nil pointer answers null, which client.ts said
// could not happen: the frontend crashed on the first field it read.
func TestANilPointerAnswerIsNullInTheClient(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/maybe", func(*aemeath.Ctx, struct{}) (*found, error) { return nil, nil })
	aemeath.GET(app, "/always", func(*aemeath.Ctx, struct{}) (found, error) { return found{}, nil })
	if _, got := askJSON(t, app, "GET", "/maybe", ""); got != "null" {
		t.Errorf("GET /maybe: %s", got)
	}
	contains(t, "client.ts", app.TypeScriptClient(), "request<Found | null>(opts, \"GET\", \"/maybe\"", "request<Found>(opts, \"GET\", \"/always\"")
}
