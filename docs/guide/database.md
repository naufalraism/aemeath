# Databases

`aemeath/db` wraps [GORM](https://gorm.io). Each database has a package of its own, so a project downloads and compiles only the driver it uses: a PostgreSQL server binary carries no SQLite.

| Database | Package | Connect with |
| :--- | :--- | :--- |
| SQLite | `aemeath/db/sqlite` | `sqlite.Open("app.db", db.WithModels(&User{}))` |
| PostgreSQL | `aemeath/db/postgres` | `postgres.Open(dsn, db.WithModels(&User{}))` |
| MySQL / MariaDB | `aemeath/db/mysql` | `mysql.Open(dsn, db.WithModels(&User{}))` |

MySQL needs version 8.0 or later and MariaDB 10.11 or later: those are the oldest the MySQL driver ([go-sql-driver/mysql](https://github.com/go-sql-driver/mysql) v1.11) supports. CI tests against MySQL 8.

`sqlite.Open(":memory:")` gives a database that lives in memory, handy in tests. It uses one connection, kept open until `Close`, because SQLite gives each connection to memory a separate, empty database.

SQLite allows one writer at a time. `sqlite.Open` makes every transaction take the write lock when it starts, waiting up to 5 seconds for it, so two requests that read and then write in a transaction queue instead of one failing with `database is locked`. For a transaction that only reads, pass `&sql.TxOptions{ReadOnly: true}` as the second argument of `Transaction`, and it does not queue. Inside a transaction, use only its `tx`: a write through `db.From(c)` would wait for the transaction it is part of. To choose the lock yourself, put it in the file name: `app.db?_txlock=deferred`.

**SQLite does not check foreign keys** unless you ask: a note of a user that does not exist is stored, which PostgreSQL and MySQL refuse. Turn the check on in the file name:

```go
plugin, err := sqlite.Open("app.db?_pragma=foreign_keys(1)")
```

It is off by default because it can delete rows. SQLite changes a table by making a new one and dropping the old, and with the check on, dropping `users` deletes the rows that point to it with `OnDelete:CASCADE`: `Migrator().DropColumn(&User{}, "name")` emptied the notes of every user. Make such changes with the database opened **without** `foreign_keys(1)`, and keep a copy of the file.

```go
import (
	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/postgres"
)

plugin, err := postgres.Open(os.Getenv("DATABASE_URL"), db.WithModels(&User{}))
// DATABASE_URL=postgres://user:password@localhost:5432/app?sslmode=disable
if err != nil {
	log.Fatal(err)
}
if err := app.RegisterPlugin(plugin); err != nil {
	log.Fatal(err)
}
```

Registering the plugin does three things: handlers can call `db.From(c)`, `/readyz` pings the database (see `EnableHealth`), and the connection pool is closed on graceful shutdown.

## DSN formats

```text
postgres://user:password@localhost:5432/app?sslmode=disable
user:password@tcp(localhost:3306)/app          # MySQL; parseTime=true is added for you
```

Use `sslmode=require` (or stricter) for PostgreSQL and `tls=true` for MySQL when the database is not on the same machine.

## What you get by default

- **Connection pool** of 25 open and 5 idle connections, recycled every 30 minutes. Change it with `db.WithPool(maxOpen, maxIdle, maxLifetime)`.
- **Real error types.** GORM runs with `TranslateError`, so a duplicate key is `gorm.ErrDuplicatedKey` on every database. `db.Translate(err, "user")` turns the common ones into HTTP errors: not found becomes 404, a duplicate becomes 409, and anything else is passed through (and logged as a 500 by the server).
- **MySQL times** are scanned into `time.Time` (`parseTime` is forced on).
- **A log of failed and slow statements** (over 200 ms) in the app's own log, with the place in your code, a missing row excepted. The SQL is written with its placeholders (`$1`, `?`) and **without the values**, so e-mail addresses, password hashes and tokens stay out of it. In the text of the error, a value is written as `***`. An error that your handler **returns** is logged as a 500 with its whole text, and MySQL and PostgreSQL put a value they refuse into it (`Incorrect integer value: 'ana@example.com' for column 'age'`): check the input first, or return an error of your own. `db.WithConfig` keeps this log unless the configuration you pass sets its own `Logger`.

> **Never pass text from a request as GORM's condition.** `First(&user, c.Param("id"))` takes a text as SQL: a visitor who sends `name='admin'` as the id gets that user. A number is safe (`ID uint` with `path:"id"`, as the generated code has it), and so is a placeholder: `First(&user, "id = ?", id)`. The same goes for `Order`, `Select` and `Where` with text you put together yourself.

> **`Save` can bring a deleted row back.** When the row is gone, GORM inserts it again. To change a row that must still be there, use `Model(&User{}).Where("id = ?", id).Updates(...)` and look at `RowsAffected`, or read the row afterwards.

```go
aemeath.POST(app, "/users", func(c *aemeath.Ctx, in CreateUser) (User, error) {
	u := User{Name: in.Name, Email: in.Email}
	if err := db.From(c).Create(&u).Error; err != nil {
		return User{}, db.Translate(err, "user") // duplicate email -> 409
	}
	return u, nil
})
```

## Two databases

`db.From(c)` and `aemeath.Get[*gorm.DB](c)` find the database by its type, `*gorm.DB`, so a second database registered the same way replaces the first: Aemeath logs a warning (`Provide replaces the value provided earlier`) and every handler reads the last one. Give the second database a type of its own:

```go
type AnalyticsDB struct{ *gorm.DB }

primary, err := postgres.Open(os.Getenv("DATABASE_URL"), db.WithModels(&User{}))
if err != nil {
	log.Fatal(err)
}
if err := app.RegisterPlugin(primary); err != nil { // db.From(c), and /readyz "database"
	log.Fatal(err)
}
analytics, err := postgres.Open(os.Getenv("ANALYTICS_URL"))
if err != nil {
	log.Fatal(err)
}
aemeath.Provide(app, AnalyticsDB{analytics.DB})
app.AddReadyCheck("analytics", func(ctx context.Context) error {
	sqlDB, err := analytics.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
})
app.OnShutdownLast(func(context.Context) error { return analytics.Close() }) // after the jobs that use it
```

A handler reads it with `aemeath.MustGet[AnalyticsDB](c)`. Registering the same plugin twice is refused with an error, and readiness checks that share a name are numbered in `/readyz` (`database`, `database (2)`), so a failing one is always visible.

## Migrations

`db.WithModels` runs GORM `AutoMigrate` at startup. That is convenient for development and small apps. For a production schema that changes over time, prefer reviewed SQL migrations (for example `golang-migrate` or `atlas`) and leave `WithModels` off.

## Tests against a real database

The package ships a shared test suite that runs against SQLite, PostgreSQL and MySQL. The PostgreSQL and MySQL tests are skipped unless these variables are set:

```bash
AEMEATH_TEST_POSTGRES_DSN='postgres://postgres:postgres@localhost:5432/test?sslmode=disable' \
AEMEATH_TEST_MYSQL_DSN='root:root@tcp(localhost:3306)/test' \
go test ./db/...
```
