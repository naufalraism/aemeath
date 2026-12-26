package aemeath_test

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A React app draws /tasks/7 itself, but reloading that page asks the server
// for a file that does not exist: Static answers 404.
func TestSPA(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dist")
	for name, content := range map[string]string{
		"dist/index.html": "<title>app</title>", "dist/assets/app.js": "run()", "dist/.env": "SECRET",
		"dist/admin/index.html": "<title>admin</title>", "secret.txt": "SECRET",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := aemeath.New()
	aemeath.GET(app, "/api/tasks", func(*aemeath.Ctx, struct{}) (string, error) { return "api", nil })
	app.SPA("/", dir)
	app.SPA("/panel", dir)

	const browser = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	get := func(method, path, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		path, accept string
		code         int
		body         string
	}{
		{"/", browser, 200, "<title>app"},
		{"/tasks/7", browser, 200, "<title>app"},
		{"/tasks/7/", browser, 200, "<title>app"},
		{"/user/ann@example.com", browser, 200, "<title>app"}, // a dot does not make it a file
		{"/panel/tasks/7", browser, 200, "<title>app"},
		{"/assets/app.js", "*/*", 200, "run()"},
		{"/admin/", browser, 200, "<title>admin"}, // a folder with its own page
		{"/api/tasks", browser, 200, "api"},

		// What is not a page stays a 404: a script that gets HTML fails with a
		// puzzling "Unexpected token <", and so does a fetch.
		{"/assets/old.js", "*/*", 404, ""},
		{"/assets/old.js", browser, 404, ""},
		{"/api/typo", "*/*", 404, ""},
		{"/api/typo", "application/json", 404, ""},
		{"/tasks/7", "", 404, ""},
		{"/robots.txt", "text/plain,text/html", 404, ""},
		{"/.env", browser, 404, ""},
		{"/.git/config", browser, 404, ""},
	} {
		w := get("GET", tc.path, tc.accept)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.body) || strings.Contains(w.Body.String(), "SECRET") {
			t.Errorf("GET %s (%s): %d %q, want %d %q", tc.path, tc.accept, w.Code, w.Body, tc.code, tc.body)
		}
		if tc.code == 404 && strings.Contains(w.Body.String(), "<title>") {
			t.Errorf("GET %s: a 404 with the app's page", tc.path)
		}
	}
	for _, path := range []string{"/../secret.txt", "/%2e%2e/secret.txt", "/..%2fsecret.txt"} {
		if w := get("GET", path, browser); strings.Contains(w.Body.String(), "SECRET") {
			t.Errorf("%s left the folder", path)
		}
	}

	w := get("GET", "/tasks/7", browser)
	h := w.Header()
	if h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Cache-Control") != "no-cache" || h.Get("Vary") != "Accept" {
		t.Errorf("headers of a page: %v", h)
	}
	if cc := get("GET", "/", browser).Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("/ has Cache-Control %q: after a deploy it would name scripts that are gone", cc)
	}
	if cc := get("GET", "/assets/app.js", "*/*").Header().Get("Cache-Control"); cc != "" {
		t.Errorf("a script has Cache-Control %q", cc)
	}
	if w := get("HEAD", "/tasks/7", browser); w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", w.Code, w.Body)
	}
	if w := get("POST", "/tasks/7", browser); w.Code != 405 {
		t.Errorf("POST: %d, want 405", w.Code)
	}

	// Before "npm run build" there is no index.html.
	empty := aemeath.New()
	empty.SPA("/", filepath.Join(root, "missing"))
	r := httptest.NewRequest("GET", "/tasks/7", nil)
	r.Header.Set("Accept", browser)
	rec := httptest.NewRecorder()
	empty.ServeHTTP(rec, r)
	if rec.Code != 404 {
		t.Errorf("without a build: %d, want 404", rec.Code)
	}
}
