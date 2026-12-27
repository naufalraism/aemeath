package db

import (
	"context"
	"testing"

	"gorm.io/gorm"
)

// GORM logs failed and slow statements. With values filled in, a duplicate
// sign-up wrote the e-mail address and the password hash into the log; the
// log keeps the SQL with placeholders instead ($1, ?), and the values stay
// out.
func TestTheSQLLogLeavesValuesOut(t *testing.T) {
	var l any = newSQLLog()
	f, ok := l.(gorm.ParamsFilter)
	if !ok {
		t.Fatal("the default logger does not filter parameters, so GORM writes the values into the SQL it logs")
	}
	sql, params := f.ParamsFilter(context.Background(), `INSERT INTO "accounts" ("email","password") VALUES ($1,$2)`, "ana@example.com", "$2a$10$hash")
	if len(params) != 0 {
		t.Fatalf("the logger keeps the values %v for %q", params, sql)
	}
}
