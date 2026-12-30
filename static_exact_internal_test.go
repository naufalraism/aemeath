package aemeath

import (
	"mime"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestServingAFolder(t *testing.T) {
	if err := mime.AddExtensionType(".xhtml", "application/xhtml+xml"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, content := range map[string]string{
		"index.html": "<p>home", "page.xhtml": "<html/>", "feed.xml": "<a/>", "note": "<!doctype html>",
		"sub/a.txt": "a", "full/index.html": "<p>full", ".env": "x", ".well-known/a.txt": "public",
	} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const page, bytes = "text/html; charset=utf-8", "application/octet-stream"
	static, _ := loggedApp()
	static.Static("/s/", dir)
	spa, _ := loggedApp()
	spa.SPA("/s", dir)
	ask := func(app *App, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept", "text/html")
		app.ServeHTTP(w, r)
		return w
	}
	check := func(app *App, name, path string, code int, header, want string) {
		t.Helper()
		if w := ask(app, path); w.Code != code || w.Header().Get(header) != want {
			t.Errorf("%s %s: %d %v, want %d and %s: %s", name, path, w.Code, w.Header(), code, header, want)
		}
	}
	for name, app := range map[string]*App{"static": static, "spa": spa} {
		check(app, name, "/s/", 200, "Content-Type", page)
		check(app, name, "/s", 301, "Location", "/s/")
		check(app, name, "/s/full/", 200, "Content-Type", page)
		check(app, name, "/s/note", 200, "Content-Type", bytes)
		check(app, name, "/s/page.xhtml", 200, "Content-Security-Policy", "")
		check(app, name, "/s/feed.xml", 200, "Content-Security-Policy", "sandbox")
		check(app, name, "/s/.env", 404, "Location", "")
		check(app, name, "/s/.well-known/a.txt", 200, "Location", "")
		check(app, name, "/s/a%00b.txt", 404, "Location", "")
	}
	check(static, "static", "/s/sub/", 404, "Location", "")
	check(spa, "spa", "/s/sub/", 200, "Content-Type", page) // a page of the app
	check(spa, "spa", "/s/", 200, "Cache-Control", "no-cache")
	check(spa, "spa", "/s/index.html", 301, "Cache-Control", "no-cache")
	check(spa, "spa", "/s/tasks/7", 200, "Cache-Control", "no-cache")
	check(spa, "spa", "/s/sub/a.txt", 200, "Cache-Control", "")

	if runtime.GOOS != "linux" {
		return
	}
	open := func() int {
		fds, _ := os.ReadDir("/proc/self/fd")
		return len(fds)
	}
	for name, app := range map[string]*App{"static": static, "spa": spa} {
		for _, path := range strings.Fields("/s/ /s/sub/ /s/full/ /s/note /s/tasks/7 /s/.env") {
			before := open()
			for range 30 {
				ask(app, path)
			}
			if n := open(); n > before+10 {
				t.Errorf("%s %s: %d files stay open", name, path, n-before)
			}
		}
	}
}

// A dot alone is the folder itself, not a file that is hidden.
func TestWhatIsHidden(t *testing.T) {
	for name, want := range map[string]bool{
		"/a/./b": false, ".": false, "/": false, "/.well-known/x": false, "/a.b/c.": false,
		"/.env": true, "/a/.git/x": true, "/..a": true, "/.well-known2/x": true,
	} {
		if hidden(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}
