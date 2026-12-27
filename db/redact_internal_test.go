package db

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// Databases put the value they refuse into the text of the error, and the
// log promises to leave values out. Names stay: they say what is wrong.
func TestTheSQLLogLeavesValuesOutOfErrors(t *testing.T) {
	const sql = `SELECT "emial" FROM "users" WHERE "age" = $1`
	for text, want := range map[string]string{
		// MySQL and MariaDB
		"Error 1062 (23000): Duplicate entry 'ana@example.com' for key 'users.email'":                                                                                 "Error 1062 (23000): Duplicate entry '***' for key 'users.email'",
		"Error 1062 (23000): Duplicate entry 'O'Brien' for key 'users.name'":                                                                                          "Error 1062 (23000): Duplicate entry '***' for key 'users.name'",
		"Error 1062 (23000): Duplicate entry 'x' for key 'y' for key 'users.name'":                                                                                    "Error 1062 (23000): Duplicate entry '***' for key 'users.name'",
		"Error 1366 (HY000): Incorrect integer value: 'ana@example.com' for column 'age' at row 1":                                                                    "Error 1366 (HY000): Incorrect integer value: '***' for column 'age' at row 1",
		"Error 1366 (22007): Incorrect integer value: 'ana@example.com' for column `a`.`users`.`age` at row 1":                                                        "Error 1366 (22007): Incorrect integer value: '***' for column `a`.`users`.`age` at row 1",
		"Error 1292 (22007): Truncated incorrect DOUBLE value: 'a\nb'":                                                                                                "Error 1292 (22007): Truncated incorrect DOUBLE value: '***'",
		"Error 1690 (22003): BIGINT value is out of range in '(`a`.`t`.`n` + 123456)'":                                                                                "Error 1690 (22003): BIGINT value is out of range in '***'",
		"Error 1406 (22001): Data too long for column 'name' at row 1":                                                                                                "",
		"Error 1048 (23000): Column 'name' cannot be null":                                                                                                            "",
		"Error 1146 (42S02): Table 'app.users' doesn't exist":                                                                                                         "",
		"Error 1364 (HY000): Field 'name' doesn't have a default value":                                                                                               "",
		"Error 1054 (42S22): Unknown column 'emial' in 'field list'":                                                                                                  "",
		"Error 3819 (HY000): Check constraint 'users_chk_1' is violated.":                                                                                             "",
		"Error 1452 (23000): Cannot add or update a child row: a foreign key constraint fails (`a`.`b`, CONSTRAINT `fk` FOREIGN KEY (`u`) REFERENCES `users` (`id`))": "",
		"Error 1054 (42S22): Unknown column 'emial' in 'where clause'":                                                                                                "",
		"Error 1142 (42000): INSERT command denied to user 'app'@'10.0.0.1' for table 'users'":                                                                        "",
		"can't store 'ana@example.com'":                                                                                                                               "can't store '***'",
		"value 'ana@example.com":                                                                                                                                      "value '***",
		// PostgreSQL
		`ERROR: invalid input syntax for type integer: "ana@example.com" (SQLSTATE 22P02)`:                                           `ERROR: invalid input syntax for type integer: "***" (SQLSTATE 22P02)`,
		`ERROR: invalid input syntax for type uuid: "a "b" c" (SQLSTATE 22P02)`:                                                      `ERROR: invalid input syntax for type uuid: "***" (SQLSTATE 22P02)`,
		`ERROR: value "99999999999" is out of range for type integer (SQLSTATE 22003)`:                                               `ERROR: value "***" is out of range for type integer (SQLSTATE 22003)`,
		`ERROR: date/time field value out of range: "2020-13-45" (SQLSTATE 22008)`:                                                   `ERROR: date/time field value out of range: "***" (SQLSTATE 22008)`,
		`ERROR: duplicate key value violates unique constraint "users_email_key" (SQLSTATE 23505)`:                                   "",
		`ERROR: null value in column "name" of relation "users" violates not-null constraint (SQLSTATE 23502)`:                       "",
		`ERROR: insert or update on table "b" violates foreign key constraint "fk" (SQLSTATE 23503)`:                                 "",
		`ERROR: relation "userz" does not exist (SQLSTATE 42P01)`:                                                                    "",
		`ERROR: column "emial" does not exist (SQLSTATE 42703)`:                                                                      "",
		`ERROR: column reference "id" is ambiguous (SQLSTATE 42702)`:                                                                 "",
		`ERROR: syntax error at or near "FROM" (SQLSTATE 42601)`:                                                                     "", // it is in the SQL
		`failed to encode args[0]: unable to encode "ana@example.com" into binary format for int4 (OID 23): cannot find encode plan`: `failed to encode args[0]: unable to encode "***" into binary format for int4 (OID 23): cannot find encode plan`,
		// SQLite and database/sql
		"UNIQUE constraint failed: users.email": "",
		"no such column: emial":                 "",
		`sql: Scan error on column index 1, name "age": converting driver.Value type string ("ana@example.com") to a int: invalid syntax`: `sql: Scan error on column index 1, name "age": converting driver.Value type string ("***") to a int: invalid syntax`,
		"dial tcp 127.0.0.1:5432: connect: connection refused":                                                                            "",
		"it's": "",
		"":     "",
	} {
		if want == "" {
			want = text
		}
		if got := withoutValues(text, sql); got != want {
			t.Errorf("%q\n got %q\nwant %q", text, got, want)
		}
	}

	var out bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&out, nil)))
	l := newSQLLog()
	l.app.Store(app)
	l.Trace(t.Context(), time.Now(), func() (string, int64) { return sql, 0 }, errors.New("Incorrect integer value: 'ana@example.com' for column 'age' at row 1"))
	if s := out.String(); strings.Contains(s, "ana@") || !strings.Contains(s, "for column 'age'") {
		t.Errorf("logged: %s", s)
	}
}
