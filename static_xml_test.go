package aemeath_test

import (
	"mime"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/storage"
)

// A browser draws application/xml as a page and runs the scripts in it, and
// what is XML depends on the system's list: an uploaded .xsd ran as a page of
// the site (seen with Chromium).
func TestXMLFilesCannotRunScripts(t *testing.T) {
	for ext, typ := range map[string]string{".aemxml": "application/xml", ".aemdata": "application/vnd.test+xml"} {
		if err := mime.AddExtensionType(ext, typ); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	app := aemeath.New()
	app.Static("/s", dir)
	app.Handle("GET", "/f/{name}", func(c *aemeath.Ctx) error { return c.File(filepath.Join(dir, c.Param("name"))) })
	for name, want := range map[string]string{
		"a.xml": "sandbox", "a.aemxml": "sandbox", "a.aemdata": "sandbox",
		"a.html": "", "a.svg": "", "a.txt": "", "a.png": "", "noext": "",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("<a/>"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"/s/", "/f/"} {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", p+name, nil))
			if got := w.Header().Get("Content-Security-Policy"); w.Code != 200 || got != want {
				t.Errorf("%s%s: %d, Content-Security-Policy %q, want %q", p, name, w.Code, got, want)
			}
		}
	}
	// An extension the storage does not list, but the system calls XML.
	f, err := os.Open(filepath.Join(dir, "a.xml"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	stored, err := storage.NewLocal(t.TempDir()).Save(t.Context(), "x.AEMXML", f)
	if err != nil || filepath.Ext(stored) != ".txt" {
		t.Errorf("stored as %q (%v), want .txt appended", stored, err)
	}
}
