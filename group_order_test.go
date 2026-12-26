package aemeath

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Options after a route, and Options or Use after a sub-group, used to be
// ignored for what was registered already: with a login check, a route that
// looked protected answered everybody.
func TestGroupSetupTooLatePanics(t *testing.T) {
	open := func(c *Ctx) error { return c.Text(200, "open") }
	typed := func(c *Ctx, _ struct{}) (string, error) { return "open", nil }
	deny := func(HandlerFunc) HandlerFunc {
		return func(*Ctx) error { return Unauthorized("no") }
	}
	late := map[string]func(app *App){
		"Options after Handle": func(app *App) {
			g := app.Group("/a")
			g.Handle("GET", "/x", open)
			g.Options(RequireAuth())
		},
		"Options after a typed route": func(app *App) {
			g := app.Group("/a")
			GET(g, "/x", typed)
			g.Options(RequireAuth())
		},
		"Options after EnableDocs": func(app *App) {
			g := app.Group("/a")
			g.EnableDocs(Info{Title: "t", Version: "1"})
			g.Options(RequireAuth())
		},
		"Options after a sub-group": func(app *App) {
			g := app.Group("/a")
			g.Group("/x")
			g.Options(RequireAuth())
		},
		"Use after a sub-group": func(app *App) {
			g := app.Group("/a")
			g.Group("/x")
			g.Use(deny)
		},
	}
	for name, setup := range late {
		func() {
			defer func() {
				msg, _ := recover().(string)
				if !strings.Contains(msg, `group "/a"`) || !strings.Contains(msg, "before") {
					t.Errorf("%s: panic %q, want one that names the group and the order", name, msg)
				}
			}()
			setup(New())
		}()
	}

	// What keeps working: Use after routes covers them, and a sub-group may
	// have options of its own.
	app := New()
	g := app.Group("/a")
	g.Handle("GET", "/x", open)
	g.Use(deny)
	sub := g.Group("/sub")
	sub.Options(RequireAuth())
	sub.Handle("GET", "/y", open)
	for _, path := range []string{"/a/x", "/a/sub/y"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 {
			t.Errorf("%s: %d, want 401", path, w.Code)
		}
	}
}
