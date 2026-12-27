// Package sqlite connects the database plugin to a SQLite file. The driver
// is written in Go: no C compiler is needed.
//
//	plugin, err := sqlite.Open("app.db", db.WithModels(&User{}))
package sqlite

import (
	"errors"
	"strings"

	gsqlite "github.com/glebarez/sqlite"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db"
)

// Open opens the SQLite database file filename, creating it if needed; an empty
// name is an error. Pass
// db.WithModels to auto-migrate your models. While the program only writes
// its TypeScript files (see aemeath.GeneratingTypeScript), the file is not
// opened, created or migrated.
//
// An in-memory database (":memory:", "file::memory:" or mode=memory) uses a
// single connection, kept open until Close: SQLite gives every connection
// to memory a database of its own, so with a pool the tables migrated on
// one connection were missing on the others.
//
// Every transaction takes SQLite's single write lock when it starts, and waits
// up to 5 seconds for it, so transactions that read and then write queue
// instead of failing with "database is locked". A transaction that only reads
// need not queue: pass &sql.TxOptions{ReadOnly: true} to it. To choose
// yourself, put _txlock in the file name ("app.db?_txlock=deferred").
func Open(filename string, opts ...db.Option) (*db.Plugin, error) {
	if aemeath.GeneratingTypeScript() {
		filename = ":memory:"
	}
	if name, _, _ := strings.Cut(filename, "?"); name == "" {
		// An environment variable that is not set, usually. SQLite would open a
		// file called "?_txlock=immediate", or a temporary one.
		return nil, errors.New(`aemeath/db/sqlite: the file name is empty; pass one, such as "app.db", or ":memory:"`)
	}
	if inMemory(filename) {
		opts = append([]db.Option{db.WithPool(1, 1, 0)}, opts...)
	}
	return db.New(gsqlite.Open(withWriteLock(filename)), opts...)
}

// withWriteLock makes transactions BEGIN IMMEDIATE. SQLite's own default is a
// transaction that becomes a writer at its first write. When another one wrote
// or waits to write in the meantime, that step fails at once: waiting could
// never help, because each would wait for the other to finish reading.
func withWriteLock(name string) string {
	if strings.Contains(name, "?") {
		// At the end: the driver reads the first _txlock, so the caller's wins.
		return name + "&_txlock=immediate"
	}
	return name + "?_txlock=immediate"
}

// inMemory reports whether a SQLite file name opens an in-memory database.
func inMemory(name string) bool {
	return name == ":memory:" || strings.HasPrefix(name, "file::memory:") || strings.Contains(name, "mode=memory")
}
