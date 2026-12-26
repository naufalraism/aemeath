package storage_test

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/naufalraism/aemeath/storage"
)

type cancelling struct {
	reads  int
	cancel context.CancelFunc
}

func (c *cancelling) Read(p []byte) (int, error) {
	if c.reads == 50 {
		return 0, io.EOF
	}
	if c.reads++; c.reads == 5 {
		c.cancel()
	}
	return copy(p, "0123456789"), nil
}

// Save promises to stop when ctx is done, but looked at it only before the
// first byte: a cancelled upload was written to the end and kept.
func TestSaveStopsWhenTheContextEnds(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	src := &cancelling{cancel: cancel}
	name, err := storage.NewLocal(dir).Save(ctx, "a.txt", src)
	if name != "" || !errors.Is(err, context.Canceled) {
		t.Errorf("Save = %q, %v, want context.Canceled", name, err)
	}
	if src.reads != 5 {
		t.Errorf("%d reads, want it to stop after the fifth", src.reads)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("%d files left behind", len(left))
	}
}
