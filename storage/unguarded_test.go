package storage_test

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/naufalraism/aemeath/storage"
)

// An upload that breaks off leaves no half file behind.
func TestABrokenUploadLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	src := io.MultiReader(strings.NewReader("half"), iotest.ErrReader(errors.New("gone")))
	if name, err := storage.NewLocal(dir).Save(t.Context(), "a.txt", src); err == nil || name != "" {
		t.Errorf("Save: %q, %v", name, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
