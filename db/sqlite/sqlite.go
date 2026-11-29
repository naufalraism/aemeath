// Package sqlite connects the database plugin to a SQLite file. The driver
// is written in Go: no C compiler is needed.
//
//	plugin, err := sqlite.Open("app.db", db.WithModels(&User{}))
package sqlite

import (
	"strings"

	gsqlite "github.com/glebarez/sqlite"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db"
)

// Open opens the SQLite database file filename, creating it if needed. Pass
// db.WithModels to auto-migrate your models. While the program only writes
// its TypeScript files (see aemeath.GeneratingTypeScript), the file is not
// opened, created or migrated.
//
// An in-memory database (":memory:", "file::memory:" or mode=memory) uses a
// single connection, kept open until Close: SQLite gives every connection
// to memory a database of its own, so with a pool the tables migrated on
// one connection were missing on the others.
func Open(filename string, opts ...db.Option) (*db.Plugin, error) {
	if aemeath.GeneratingTypeScript() {
		filename = ":memory:"
	}
	if inMemory(filename) {
		opts = append([]db.Option{db.WithPool(1, 1, 0)}, opts...)
	}
	return db.New(gsqlite.Open(filename), opts...)
}

// inMemory reports whether a SQLite file name opens an in-memory database.
func inMemory(name string) bool {
	return name == ":memory:" || strings.HasPrefix(name, "file::memory:") || strings.Contains(name, "mode=memory")
}
