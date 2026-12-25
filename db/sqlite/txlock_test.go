package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/sqlite"
)

type counter struct {
	ID uint `gorm:"primaryKey"`
	N  int
}

func openCounter(t *testing.T, name string) *db.Plugin {
	t.Helper()
	p, err := sqlite.Open(name, db.WithModels(&counter{}), db.WithConfig(&gorm.Config{Logger: logger.Discard}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if err := p.DB.Create(&counter{ID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

// addOne reads the counter and writes it back in one transaction, the way
// "check the stock, then sell one" does.
func addOne(p *db.Plugin) error {
	return p.DB.Transaction(func(tx *gorm.DB) error {
		var c counter
		if err := tx.First(&c, 1).Error; err != nil {
			return err
		}
		return tx.Model(&c).Update("n", c.N+1).Error
	})
}

// ignoreTheDisk opens the pool's n connections and makes them wait a minute for
// the write lock instead of 5 seconds, without waiting for the disk. SQLite's
// queue is not first come, first served, so on a slow disk an unlucky
// transaction ran out of its 5 seconds (seen on a Windows CI machine). That is
// the documented limit, not the bug tested here, which fails without waiting.
func ignoreTheDisk(t *testing.T, p *db.Plugin, n int) {
	t.Helper()
	pool, err := p.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(n)
	pool.SetMaxIdleConns(n)
	for range n {
		c, err := pool.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }() // after the loop, so that every round gets another one
		for _, pragma := range []string{"PRAGMA busy_timeout = 60000", "PRAGMA synchronous = OFF"} {
			if _, err := c.ExecContext(context.Background(), pragma); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// SQLite starts a transaction as a reader. When two transactions had both
// read, neither could become the writer, and one failed at once with
// "database is locked", without waiting for its turn: a 500 in the handler.
// Transactions now start as writers, so they queue.
func TestTransactionsThatReadThenWriteWaitForEachOther(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		filepath.Join(dir, "plain.db"),
		"file:" + filepath.ToSlash(filepath.Join(dir, "query.db")) + "?_pragma=foreign_keys(1)",
	} {
		p := openCounter(t, name)
		const people, times = 8, 25
		ignoreTheDisk(t, p, people)
		var wg sync.WaitGroup
		errs := make(chan error, people*times)
		for range people {
			wg.Go(func() {
				for range times {
					if err := addOne(p); err != nil {
						errs <- err
					}
				}
			})
		}
		wg.Wait()
		close(errs)
		if n := len(errs); n > 0 {
			t.Errorf("%s: %d of %d transactions failed, the first with: %v", filepath.Base(name), n, people*times, <-errs)
		}
		var c counter
		if err := p.DB.First(&c, 1).Error; err != nil || c.N != people*times {
			t.Errorf("%s: the counter is %d (%v), want %d", filepath.Base(name), c.N, err, people*times)
		}
	}
}

// A _txlock in the file name is the caller's choice and stays: deferred
// transactions may then run side by side while they only read.
func TestTxlockInTheFileNameWins(t *testing.T) {
	p := openCounter(t, filepath.Join(t.TempDir(), "own.db")+"?_txlock=deferred")
	err := p.DB.Transaction(func(first *gorm.DB) error {
		var c counter
		if err := first.First(&c, 1).Error; err != nil {
			return err
		}
		return p.DB.Transaction(func(second *gorm.DB) error { return second.First(&c, 1).Error })
	})
	if err != nil {
		t.Errorf("two deferred transactions that only read: %v", err)
	}
}

// A transaction opened as read-only does not queue behind a writer.
func TestReadOnlyTransactionsDoNotQueue(t *testing.T) {
	p := openCounter(t, filepath.Join(t.TempDir(), "ro.db"))
	err := p.DB.Transaction(func(*gorm.DB) error { // holds the writer's place
		return p.DB.Transaction(func(tx *gorm.DB) error {
			var c counter
			return tx.First(&c, 1).Error
		}, &sql.TxOptions{ReadOnly: true})
	})
	if err != nil {
		t.Errorf("a read-only transaction beside a writer: %v", err)
	}
}
