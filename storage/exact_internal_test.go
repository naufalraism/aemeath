package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type cutShort struct{}

func (cutShort) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestWhatAFailedSaveSaysAndLeaves(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Local{UploadDir: filepath.Join(file, "x")}).Save(t.Context(), "a", strings.NewReader("a")); err == nil || !strings.Contains(err.Error(), "create upload directory") {
		t.Errorf("a file in the way of the folder: %v", err)
	}
	s := NewLocal(filepath.Join(dir, "up"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Save(ctx, "a", strings.NewReader("a")); !errors.Is(err, context.Canceled) {
		t.Errorf("a request that ended: %v", err)
	}
	if runtime.GOOS == "linux" {
		if _, err := (&Local{UploadDir: "/proc/self"}).Save(t.Context(), "a", strings.NewReader("a")); err == nil || !strings.Contains(err.Error(), "failed to create file") {
			t.Errorf("a folder that takes no files: %v", err)
		}
		open := func() int { fds, _ := os.ReadDir("/proc/self/fd"); return len(fds) }
		before := open()
		for range 30 {
			_, _ = s.Save(t.Context(), "a", cutShort{})
		}
		if n := open(); n > before+10 {
			t.Errorf("%d files stay open", n-before)
		}
	}
	if left, _ := os.ReadDir(s.UploadDir); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	a, _ := s.Save(t.Context(), "a", strings.NewReader("a"))
	if b, err := s.Save(t.Context(), "a", strings.NewReader("a")); err != nil || a == b {
		t.Errorf("%s %s %v", a, b, err)
	}
	for in, want := range map[string]string{"": "file", "/": "file", `a\\`: "file", "a/b": "b", `a\b/c`: "c", ".": "file", "..": "file", "x": "x"} {
		if got := safeBase(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
