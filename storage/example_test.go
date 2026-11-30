package storage_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/naufalraism/aemeath/storage"
)

// Local keeps uploads in a folder. Save stores the file under a new name
// derived from the one the user sent, without its path, so
// "../../etc/report.pdf" cannot leave the folder, and returns that name;
// Delete removes it. Code written against the storage.Storage interface
// works with another store too.
func ExampleLocal() {
	dir, err := os.MkdirTemp("", "uploads")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	var store storage.Storage = storage.NewLocal(dir)
	ctx := context.Background()
	name, err := store.Save(ctx, "../../etc/report.pdf", strings.NewReader("%PDF-1.7"))
	if err != nil {
		panic(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, name))
	fmt.Println(filepath.Base(name) == name, filepath.Ext(name), string(b))

	fmt.Println(store.Delete(ctx, name))
	_, err = os.Stat(filepath.Join(dir, name))
	fmt.Println(os.IsNotExist(err))
	// Output:
	// true .pdf %PDF-1.7
	// <nil>
	// true
}
