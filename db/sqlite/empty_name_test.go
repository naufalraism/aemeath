package sqlite_test

import (
	"os"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db/sqlite"
)

// sqlite.Open(os.Getenv("DATABASE_PATH")) without the variable made a file
// called "?_txlock=immediate" and went on.
func TestAnEmptyFileNameIsAnError(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"", "?_txlock=deferred"} {
		p, err := sqlite.Open(name)
		if err == nil {
			_ = p.Close()
			t.Errorf("%q was opened", name)
		}
	}
	files, err := os.ReadDir(".")
	if err != nil || len(files) != 0 {
		t.Errorf("files left: %v, %v", files, err)
	}
	// Writing the TypeScript needs no database, so none has to be named.
	t.Setenv(aemeath.EnvTypeScriptOut, "x")
	p, err := sqlite.Open("")
	if err != nil {
		t.Fatalf("while writing TypeScript: %v", err)
	}
	_ = p.Close()
}
