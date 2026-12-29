package sqlite_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/sqlite"
)

// A migration that fails is the error of Open, and the file is closed: it can
// be deleted, on Windows too.
func TestAMigrationThatFails(t *testing.T) {
	type Row struct {
		ID   int64
		Name string
	}
	path := filepath.Join(t.TempDir(), "app.db")
	good, err := sqlite.Open(path, db.WithModels(&Row{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := good.DB.Exec("DROP TABLE rows").Error; err != nil {
		t.Fatal(err)
	}
	if err := good.DB.Exec("CREATE VIEW rows AS SELECT 1 AS id").Error; err != nil { // a table cannot have its name
		t.Fatal(err)
	}
	if err := good.Close(); err != nil {
		t.Fatal(err)
	}
	if err := good.Close(); err != nil {
		t.Errorf("a second Close: %v", err)
	}
	p, err := sqlite.Open(path, db.WithModels(&Row{}))
	if err == nil || p != nil || !strings.Contains(err.Error(), "failed to migrate database") {
		t.Fatalf("%v %v", p, err)
	}
	if err := os.Remove(path); err != nil {
		t.Error(err)
	}
}
