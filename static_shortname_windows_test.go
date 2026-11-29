package aemeath_test

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/naufalraism/aemeath"
)

// Windows also knows each file by an 8.3 short name without the leading dot
// (.env is ENV~1, .git is GIT~1). Static refused /public/.env but served the
// same file as /public/ENV~1 (found on Windows 11, 29 November 2026).
func TestStaticHidesDotfilesBehindTheirShortNames(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "SECRET=123")
	write(".git/config", "[core] secret=abc")
	write("a-rather-long-file-name.txt", "public text")

	envShort := shortBase(t, filepath.Join(dir, ".env"))
	gitShort := shortBase(t, filepath.Join(dir, ".git"))
	longShort := shortBase(t, filepath.Join(dir, "a-rather-long-file-name.txt"))

	app := aemeath.New()
	app.Static("/public", dir)
	get := func(p string) (int, string) {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		return rec.Code, rec.Body.String()
	}
	for _, p := range []string{
		"/public/" + envShort,
		"/public/" + strings.ToLower(envShort),
		"/public/" + gitShort + "/config",
	} {
		if code, body := get(p); code != 404 || strings.Contains(body, "secret") || strings.Contains(body, "SECRET") {
			t.Errorf("GET %s: %d %q, want 404", p, code, body)
		}
	}
	// An ordinary file is still served under its short name, as before.
	if code, body := get("/public/" + longShort); code != 200 || body != "public text" {
		t.Errorf("GET /public/%s (an ordinary file): %d %q, want 200", longShort, code, body)
	}
}

// shortBase returns the 8.3 short name of path's last element, or skips the
// test when the volume does not create short names.
func shortBase(t *testing.T, path string) string {
	t.Helper()
	in, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 1024)
	n, err := syscall.GetShortPathName(in, &buf[0], uint32(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	short := filepath.Base(syscall.UTF16ToString(buf[:n]))
	if strings.EqualFold(short, filepath.Base(path)) {
		t.Skipf("this volume has no 8.3 short names (%s), so there is nothing to test", path)
	}
	return short
}
