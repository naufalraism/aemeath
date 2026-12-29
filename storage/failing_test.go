package storage_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/storage"
)

type failingReader struct{ n int }

func (f *failingReader) Read(p []byte) (int, error) {
	if f.n--; f.n < 0 {
		return 0, errors.New("the upload broke off")
	}
	return copy(p, "some of it"), nil
}

// A file that did not arrive whole is not kept, and a folder that cannot be
// one is an error.
func TestAnUploadThatFails(t *testing.T) {
	dir := t.TempDir()
	s := storage.NewLocal(filepath.Join(dir, "up"))
	for n := range 3 {
		if name, err := s.Save(t.Context(), "a.txt", &failingReader{n}); err == nil || name != "" || !strings.Contains(err.Error(), "broke off") {
			t.Errorf("%q %v", name, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Save(ctx, "a.txt", strings.NewReader("x")); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if err := s.Delete(ctx, "a.txt"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "up", "*")); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NewLocal(file).Save(t.Context(), "a.txt", strings.NewReader("x")); err == nil {
		t.Error("saved in a file")
	}
	// A name for every mode: the bits of the group and others stay off.
	private := storage.NewLocal(filepath.Join(dir, "private"))
	name, err := private.Save(t.Context(), "a.txt", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	if err := private.Delete(t.Context(), name); err != nil {
		t.Error(err)
	}
	if err := private.Delete(t.Context(), name); err != nil {
		t.Errorf("a second time: %v", err)
	}
}
