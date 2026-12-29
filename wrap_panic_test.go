package aemeath_test

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A middleware that panics while it is put together did so on the first
// request; the later ones failed with a nil pointer, which says nothing.
func TestAMiddlewareThatCannotBeBuiltSaysWhyEveryTime(t *testing.T) {
	broken := func(aemeath.HandlerFunc) aemeath.HandlerFunc { panic("no key configured") }
	ok := func(c *aemeath.Ctx) error { return c.Text(200, "ok") }
	app := aemeath.New()
	app.Group("/g", broken).Handle("GET", "/x", ok)
	all := aemeath.New()
	all.Use(broken)
	all.Handle("GET", "/x", ok)
	for path, a := range map[string]*aemeath.App{"/g/x": app, "/x": all} {
		for try := range 3 {
			func() {
				defer func() {
					if p := fmt.Sprint(recover()); p != "no key configured" {
						t.Errorf("%s, request %d: %s", path, try+1, p)
					}
				}()
				a.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
			}()
		}
	}
}
