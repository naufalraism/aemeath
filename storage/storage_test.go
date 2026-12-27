package storage_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/storage"
)

// The tests LocalStorage had in the aemeath package, on storage.Local, which
// now does the work.

func TestNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	s := storage.NewLocal(dir)
	a, err := s.Save(t.Context(), "avatar.png", strings.NewReader("USER-A"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Save(t.Context(), "avatar.png", strings.NewReader("USER-B"))
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("two uploads got the same stored name")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, a)); string(data) != "USER-A" {
		t.Fatalf("first upload was overwritten: %q", data)
	}
}

func TestStaysInsideUploadDir(t *testing.T) {
	dir := t.TempDir()
	s := storage.NewLocal(filepath.Join(dir, "uploads"))
	for _, name := range []string{"../../evil.txt", `..\..\evil.txt`, "/etc/passwd", "..", ""} {
		stored, err := s.Save(t.Context(), name, strings.NewReader("x"))
		if err != nil {
			t.Fatalf("Save(%q): %v", name, err)
		}
		if strings.ContainsAny(stored, `/\`) {
			t.Fatalf("Save(%q) returned a path: %q", name, stored)
		}
		if _, err := os.Stat(filepath.Join(dir, "uploads", stored)); err != nil {
			t.Fatalf("Save(%q): file not inside upload dir: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
		t.Fatal("file escaped the upload directory")
	}
	// Delete strips directories the same way.
	outside := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), "../keep.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("Delete removed a file outside the upload directory")
	}
}

func TestFilesArePrivateByDefault(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file modes")
	}
	dir := filepath.Join(t.TempDir(), "uploads")
	s := storage.NewLocal(dir)
	name, err := s.Save(t.Context(), "a.txt", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Join(dir, name)); info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o750 {
		t.Fatalf("directory mode = %o, want 750", info.Mode().Perm())
	}
	open := &storage.Local{UploadDir: filepath.Join(t.TempDir(), "pub"), FileMode: 0o644, DirMode: 0o755}
	name, err = open.Save(t.Context(), "b.txt", strings.NewReader("y"))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Join(open.UploadDir, name)); info.Mode().Perm() != 0o644 {
		t.Fatalf("configured file mode = %o, want 644", info.Mode().Perm())
	}
}

func TestNeutralizesActiveExtensions(t *testing.T) {
	dir := t.TempDir()
	s := storage.NewLocal(dir)
	app := aemeath.New()
	app.Static("/uploads", dir)
	for name, wantSuffix := range map[string]string{
		"avatar.html":  "_avatar.html.txt",
		"x.SVG":        "_x.SVG.txt",
		"a.js":         "_a.js.txt",
		"schema.xsd":   "_schema.xsd.txt",
		"a.RNG":        "_a.RNG.txt",
		"feed.atom":    "_feed.atom.txt",
		"page.htm.":    "_page.htm.txt",
		"shell.php  ":  "_shell.php.txt",
		"photo.png":    "_photo.png",
		"notes":        "_notes",
		"../evil.html": "_evil.html.txt",
	} {
		stored, err := s.Save(t.Context(), name, strings.NewReader("\x89PNG\r\n\x1a\n<script>alert(1)</script>"))
		if err != nil {
			t.Fatalf("Save(%q): %v", name, err)
		}
		if !strings.HasSuffix(stored, wantSuffix) {
			t.Errorf("Save(%q) = %q, want suffix %q", name, stored, wantSuffix)
			continue
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/uploads/"+stored, nil))
		if ct := w.Header().Get("Content-Type"); strings.Contains(ct, "html") || strings.Contains(ct, "svg") || strings.Contains(ct, "javascript") {
			t.Errorf("%q is served as %s", stored, ct)
		}
	}
}

func TestReplacesWindowsReservedCharacters(t *testing.T) {
	st := storage.NewLocal(t.TempDir())
	for _, tc := range []struct{ in, suffix string }{
		{"x.html::$DATA", "_x.html__$DATA"},
		{"a.png:evil.html", "_a.png_evil.html.txt"},
		{"report?.pdf", "_report_.pdf"},
		{`a"b|c<d>e*.txt`, "_a_b_c_d_e_.txt"},
		{"evil\u202egnp.exe", "_evil_gnp.exe"},
		{"line\nbreak.txt", "_line_break.txt"},
	} {
		name, err := st.Save(t.Context(), tc.in, strings.NewReader("x"))
		if err != nil {
			t.Fatalf("Save(%q): %v", tc.in, err)
		}
		if strings.ContainsAny(name, "<>:\"|?*\n\u202e") || !strings.HasSuffix(name, tc.suffix) {
			t.Errorf("Save(%q) = %q, want a name ending in %q", tc.in, name, tc.suffix)
		}
	}
}

func TestDeleteOfAMissingFileIsNotAnError(t *testing.T) {
	if err := storage.NewLocal(t.TempDir()).Delete(t.Context(), "never-saved.txt"); err != nil {
		t.Fatal(err)
	}
}

// A backend over the network (S3, a CDN) needs the request's context to
// stop when the client leaves or a deadline passes. Local checks it before
// it writes or deletes anything.
func TestSaveAndDeleteStopWhenTheContextIsDone(t *testing.T) {
	dir := t.TempDir()
	s := storage.NewLocal(dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := s.Save(ctx, "a.txt", strings.NewReader("x")); !errors.Is(err, context.Canceled) {
		t.Errorf("Save with a cancelled context: err = %v, want context.Canceled", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("Save with a cancelled context wrote %d file(s)", len(entries))
	}
	name, err := s.Save(context.Background(), "b.txt", strings.NewReader("y"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, name); !errors.Is(err, context.Canceled) {
		t.Errorf("Delete with a cancelled context: err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Errorf("Delete with a cancelled context removed the file: %v", err)
	}
}

// A file system takes names up to 255 bytes. A longer client name (or one
// that becomes longer with the prefix) made every such upload fail with a
// 500; the stored name is now shortened, keeping the extension and whole
// characters.
func TestLongNamesAreShortened(t *testing.T) {
	s := storage.NewLocal(t.TempDir())
	for _, name := range []string{
		strings.Repeat("a", 300) + ".png",
		strings.Repeat("é", 200) + ".pdf",
		strings.Repeat("日", 120) + ".html", // active: still neutralized after shortening
		"x." + strings.Repeat("e", 300),    // an "extension" that long is part of the name
	} {
		stored, err := s.Save(context.Background(), name, strings.NewReader("data"))
		if err != nil {
			t.Fatalf("%d-byte name: %v", len(name), err)
		}
		if len(stored) > 200 || !utf8.ValidString(stored) {
			t.Errorf("stored name %q: %d bytes, valid UTF-8 %v", stored, len(stored), utf8.ValidString(stored))
		}
		ext := filepath.Ext(name)
		if len(ext) <= 16 && strings.ToLower(ext) != ".html" && !strings.HasSuffix(stored, ext) {
			t.Errorf("%q lost its extension %s", stored, ext)
		}
		if strings.HasSuffix(name, ".html") && !strings.HasSuffix(stored, ".html.txt") {
			t.Errorf("%q: an .html upload must still be neutralized", stored)
		}
	}
}

// Apache with mod_php runs more than .php: the default handler also takes
// .phar, .php3 to .php8, .pht and .phps (shown as highlighted source).
func TestNeutralizesPHPVariants(t *testing.T) {
	s := storage.NewLocal(t.TempDir())
	for _, ext := range []string{".phar", ".php3", ".php4", ".php5", ".php6", ".php7", ".php8", ".pht", ".phps", ".PHAR"} {
		stored, err := s.Save(t.Context(), "shell"+ext, strings.NewReader("<?php system($_GET['c']);"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(stored, ext+".txt") {
			t.Errorf("shell%s stored as %q, want .txt appended", ext, stored)
		}
	}
}
