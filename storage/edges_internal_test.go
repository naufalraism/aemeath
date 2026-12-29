package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNamesAtTheEdges(t *testing.T) {
	for in, want := range map[string]string{
		"": "file", ".": "file", "..": "file", "/": "file", `\`: "file", "a/": "file", `a\`: "file", ". . .": "file", " ": "file",
		"/a": "a", `\a`: "a", "a/b": "b", `a\b`: "b", `../../etc/passwd`: "passwd", "x.html.": "x.html", "x.html ": "x.html", "a:b": "a_b", "a\x00b": "a_b", "a\u202Eb": "a_b",
	} {
		if got := safeBase(in); got != want {
			t.Errorf("safeBase(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("a", 90)
	for in, want := range map[string]string{
		long + "0123456789":  long + "0123456789", // 100: as it is
		long + "0123456.txt": long + "012345.txt", long + "/": long + "/",
		strings.Repeat("a", 100) + ".123456789012345":  strings.Repeat("a", 84) + ".123456789012345", // 16 bytes are an extension
		strings.Repeat("a", 100) + ".1234567890123456": strings.Repeat("a", 100),                     // 17 are not
		strings.Repeat("é", 60) + ".png":               strings.Repeat("é", 48) + ".png",             // 96 bytes
		strings.Repeat("é", 60) + ".jpeg":              strings.Repeat("é", 47) + ".jpeg",            // 95 would cut one in two
		strings.Repeat("\x80", 120):                    "",                                           // no beginning of a character
	} {
		got := shorten(in, 100)
		if got != want || len(got) > 100 || utf8.ValidString(in) && !utf8.ValidString(got) {
			t.Errorf("shorten(%q) = %q, want %q", in, got, want)
		}
	}
	for typ, want := range map[string]bool{"text/html; charset=utf-8": true, "text/html": true, "image/svg+xml": true, "text/plain; charset=utf-8": false, "": false, "image/png": false} {
		if activeType(typ) != want {
			t.Errorf("activeType(%q) = %v", typ, !want)
		}
	}
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, errors.New("cut off") }

func TestAFailedSaveLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	s := NewLocal(filepath.Join(dir, "up"))
	if _, err := os.Stat(s.UploadDir); err != nil {
		t.Error("NewLocal made no directory")
	}
	if name, err := s.Save(context.Background(), "a.txt", failing{}); err == nil {
		t.Errorf("saved %s", name)
	}
	if left, _ := os.ReadDir(s.UploadDir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocal(filepath.Join(dir, "file")).Save(context.Background(), "a.txt", strings.NewReader("x")); err == nil {
		t.Error("saved into a file")
	}
	// A folder with something in it is not removed, and says so.
	if err := os.MkdirAll(filepath.Join(s.UploadDir, "d", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(context.Background(), "d"); err == nil {
		t.Error("deleting a full folder is no error")
	}
	if err := s.Delete(context.Background(), "gone"); err != nil {
		t.Errorf("deleting a missing file: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	own := &Local{UploadDir: filepath.Join(dir, "own"), FileMode: 0o640, DirMode: 0o700}
	for _, c := range []struct {
		s         *Local
		file, dir os.FileMode
	}{{s, 0o600, 0o750}, {own, 0o640, 0o700}} {
		name, err := c.s.Save(context.Background(), "a.txt", strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		f, _ := os.Stat(filepath.Join(c.s.UploadDir, name))
		d, _ := os.Stat(c.s.UploadDir)
		if f.Mode().Perm() != c.file || d.Mode().Perm() != c.dir {
			t.Errorf("%v in %v, want %v in %v", f.Mode().Perm(), d.Mode().Perm(), c.file, c.dir)
		}
	}
}
