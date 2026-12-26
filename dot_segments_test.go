package aemeath_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// An id of ".." turned DELETE /users/{id}/avatar into DELETE /avatar: the
// client called a route nobody asked for, with the caller's login.
func TestClientRefusesDotSegments(t *testing.T) {
	type in struct {
		ID string `path:"id"`
	}
	var hit []string
	app := aemeath.New()
	app.Handle("DELETE", "/users/{id}/avatar", func(c *aemeath.Ctx) error { hit = append(hit, "user "+c.Param("id")); return nil })
	app.Handle("DELETE", "/avatar", func(c *aemeath.Ctx) error { hit = append(hit, "ANOTHER ROUTE"); return nil })
	srv := httptest.NewServer(app)
	defer srv.Close()
	client := aemeath.NewClient(srv.URL)
	remove := aemeath.NewEndpoint[in, struct{}]("DELETE", "/users/{id}/avatar")
	for _, id := range []string{".", "..", ""} {
		if _, err := remove.Call(context.Background(), client, in{ID: id}); err == nil || !strings.Contains(err.Error(), `path param "id"`) {
			t.Errorf("id %q: error %v, want one about the parameter", id, err)
		}
	}
	for _, id := range []string{"7", "...", "..a", "a/../b", "%2e%2e"} {
		hit = nil
		if _, err := remove.Call(context.Background(), client, in{ID: id}); err != nil || len(hit) != 1 || hit[0] != "user "+id {
			t.Errorf("id %q: reached %v, error %v", id, hit, err)
		}
	}
}
