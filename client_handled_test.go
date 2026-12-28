package aemeath_test

import (
	"context"
	"errors"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/aetest"
)

// A route of type Handled answers what it likes, so its answer is not read
// as JSON: a CSV with status 200 was reported as an error.
func TestClientCallsAHandledRoute(t *testing.T) {
	app := aemeath.New()
	csv := aemeath.GET(app, "/csv", func(c *aemeath.Ctx, _ struct{}) (aemeath.Handled, error) {
		return aemeath.Handled{}, c.Text(200, "id;name\n1;Ann\n")
	})
	list := aemeath.GET(app, "/list", func(c *aemeath.Ctx, _ struct{}) (aemeath.Handled, error) {
		return aemeath.Handled{}, c.JSON(200, []int{1})
	})
	no := aemeath.GET(app, "/no", func(c *aemeath.Ctx, _ struct{}) (aemeath.Handled, error) {
		return aemeath.Handled{}, aemeath.NotFound("no such file")
	})
	client, ctx := aetest.NewClient(app), context.Background()
	if _, err := csv.Call(ctx, client, struct{}{}); err != nil {
		t.Errorf("csv: %v", err)
	}
	if _, err := list.Call(ctx, client, struct{}{}); err != nil {
		t.Errorf("list: %v", err)
	}
	var he *aemeath.HTTPError
	if _, err := no.Call(ctx, client, struct{}{}); !errors.As(err, &he) || he.Code != 404 || he.Message != "no such file" {
		t.Errorf("an error must still come back: %v", err)
	}
}
