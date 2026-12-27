package aemeath_test

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/naufalraism/aemeath"
)

// What docs/guide/routing.md says about a parameter with an encoded slash, and
// that each way out it names works.
func TestPathParameterWithAnEncodedSlash(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "files")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(root, "secret"), filepath.Join(dir, "a-1")} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type named struct {
		Name string `path:"name" validate:"pattern=^[a-z0-9-]+$"`
	}
	app := aemeath.New()
	app.Handle("GET", "/raw/{name}", func(c *aemeath.Ctx) error { return c.Text(200, c.Param("name")) })
	app.Handle("GET", "/root/{name}", func(c *aemeath.Ctx) error {
		f, err := os.OpenInRoot(dir, c.Param("name"))
		if err != nil {
			return aemeath.NotFound("no such file")
		}
		return f.Close()
	})
	app.Handle("GET", "/file/{name}", func(c *aemeath.Ctx) error { return c.File(filepath.Join(dir, c.Param("name"))) })
	aemeath.GET(app, "/pattern/{name}", func(_ *aemeath.Ctx, in named) (string, error) { return in.Name, nil })
	app.Static("/static", dir)
	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, w.Body.String()
	}
	if _, got := get("/raw/..%2Fsecret"); got != "../secret" {
		t.Errorf("c.Param gives %q; the guide says ../secret", got)
	}
	for _, p := range []string{"/root/", "/pattern/", "/static/", "/file/"} {
		if code, _ := get(p + "a-1"); code != 200 {
			t.Errorf("%sa-1: %d", p, code)
		}
		if code, _ := get(p + "..%2Fsecret"); code < 400 {
			t.Errorf("%s..%%2Fsecret: %d", p, code)
		}
	}
}
