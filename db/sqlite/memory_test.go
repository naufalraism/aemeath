package sqlite_test

import (
	"fmt"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/sqlite"
)

// Every connection to ":memory:" is a database of its own. With a pool, the
// migration ran on one connection and concurrent requests on others found
// "no such table" (198 of 200 inserts failed). An in-memory database now
// uses one connection, which is never closed while the plugin is open.
func TestInMemoryDatabaseIsOneDatabase(t *testing.T) {
	for _, dsn := range []string{":memory:", "file::memory:", "file:mem1?mode=memory"} {
		t.Run(dsn, func(t *testing.T) {
			p, err := sqlite.Open(dsn, db.WithModels(&Task{}), db.WithConfig(&gorm.Config{TranslateError: true, Logger: logger.Discard}))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()
			var wg sync.WaitGroup
			errs := make(chan error, 200)
			for i := range 200 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					errs <- p.DB.Create(&Task{Title: fmt.Sprint(i)}).Error
				}()
			}
			wg.Wait()
			close(errs)
			failed := 0
			var first error
			for err := range errs {
				if err != nil {
					failed++
					if first == nil {
						first = err
					}
				}
			}
			var n int64
			p.DB.Model(&Task{}).Count(&n)
			if failed > 0 || n != 200 {
				t.Errorf("%d of 200 inserts failed (first: %v), %d rows stored", failed, first, n)
			}
		})
	}
}
