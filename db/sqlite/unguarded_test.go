package sqlite_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db/sqlite"
)

// The database is open while the other hooks run, and closed when the app has
// stopped.
func TestTheDatabaseIsClosedWhenTheAppStops(t *testing.T) {
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := p.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	if err := app.RegisterPlugin(p); err != nil {
		t.Fatal(err)
	}
	srv := app.NewServer("127.0.0.1:0")
	go func() { time.Sleep(50 * time.Millisecond); _ = srv.Close() }()
	if err := app.Serve(srv); err != nil {
		t.Fatal(err)
	}
	if err := conn.Ping(); err == nil {
		_ = p.Close()
		t.Error("the database is still open")
	}
}
