// Package postgres connects the database plugin to PostgreSQL.
//
//	plugin, err := postgres.Open(os.Getenv("DATABASE_URL"))
//	// DATABASE_URL=postgres://user:password@localhost:5432/app?sslmode=disable
package postgres

import (
	"errors"
	"net/url"
	"strings"
	"time"

	pg "gorm.io/driver/postgres"

	"github.com/naufalraism/aemeath/db"
)

// Open connects to PostgreSQL. dsn is a URL ("postgres://user:pass@host:5432/name?sslmode=disable")
// or a key/value string ("host=... user=... dbname=..."). The pool defaults to 25
// open and 5 idle connections for 30 minutes; pass db.WithPool to change it.
func Open(dsn string, opts ...db.Option) (*db.Plugin, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		if _, err := url.Parse(dsn); err != nil {
			// The driver's error shows the part of the password before a "#"
			// or "/" as a bad port, and this ends up in the logs.
			return nil, errors.New("aemeath/db/postgres: the connection URL is not valid; write it as postgres://user:password@host:5432/name, with special characters in the password percent-encoded (# is %23, @ is %40, / is %2F)")
		}
	}
	all := append([]db.Option{db.WithPool(25, 5, 30*time.Minute)}, opts...)
	return db.New(pg.Open(dsn), all...)
}
