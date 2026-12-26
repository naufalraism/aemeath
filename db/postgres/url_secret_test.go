package postgres_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/db/postgres"
)

// A "#" or "/" in the password of DATABASE_URL ends the host early, and the
// error quoted the start of the password as a bad port.
func TestBadURLDoesNotShowThePassword(t *testing.T) {
	for _, dsn := range []string{
		"postgres://user:s3#cr3t@localhost:1/app", "postgresql://user:s3/cr3t@localhost:1/app",
		"postgres://user:s3cr3t%@localhost:1/app", "postgres://user:s3cr3t@local host/app",
	} {
		_, err := postgres.Open(dsn)
		if err == nil || !strings.Contains(err.Error(), "percent-encoded") {
			t.Errorf("%s: %v, want an error that says how to write the URL", dsn, err)
		} else if strings.Contains(err.Error(), "s3") || strings.Contains(err.Error(), "cr3t") {
			t.Errorf("%s: the error shows the password: %v", dsn, err)
		}
	}
}
