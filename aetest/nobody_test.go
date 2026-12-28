package aetest_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/aetest"
)

// A server gives every request a body to read, an empty one when there is
// none. Without it a handler that works in production panicked in its test.
func TestRequestWithoutABody(t *testing.T) {
	app := aemeath.New()
	app.Handle("DELETE", "/x", func(c *aemeath.Ctx) error {
		b, err := io.ReadAll(c.R.Body)
		if err != nil {
			return err
		}
		return c.JSON(200, len(b))
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	e := aemeath.NewEndpoint[struct{}, int]("DELETE", "/x")
	for name, c := range map[string]*aemeath.Client{
		"a server": aemeath.NewClient(srv.URL, aemeath.WithHTTPClient(&http.Client{})),
		"aetest":   aetest.NewClient(app),
	} {
		if n, err := e.Call(context.Background(), c, struct{}{}); n != 0 || err != nil {
			t.Errorf("%s: %d, %v", name, n, err)
		}
	}
}
