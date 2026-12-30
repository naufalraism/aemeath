package db

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
	"gorm.io/gorm/utils/tests"

	"github.com/naufalraism/aemeath"
)

func TestValuesAreTakenOutOfErrors(t *testing.T) {
	for text, want := range map[string]string{
		`nothing quoted`:                             `nothing quoted`,
		`'ana@example.com' is taken`:                 `'***' is taken`,
		`column "age" of relation "users" is x`:      `column "age" of relation "users" is x`,
		`column "age" of relation "users" got "ana"`: `column "age" of relation "users" got "***"`,
		`relation "" got 'ana'`:                      `relation "" got '***'`,
		`doesn't take "ana"`:                         `doesn't take "***"`,
		`a value '' at row 1`:                        `a value '***' at row 1`,
		`a value 'a'b' at row 1`:                     `a value '***' at row 1`,
		`a value 'ana' for key 'users.email'`:        `a value '***' for key 'users.email'`,
		`a value 'never closed`:                      `a value '***`,
		`user 'app'@'10.0.0.1' may not`:              `user 'app'@'10.0.0.1' may not`,
	} {
		got := withoutValues(text, "")
		if got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
	}
	for b := range 256 {
		want := b >= 0x80 || b == '_' || unicode.IsLetter(rune(b)) || unicode.IsDigit(rune(b))
		if isWordByte(byte(b)) != want {
			t.Errorf("%#x: %v", b, !want)
		}
	}
}

// closing is a database whose connection cannot be closed.
type closing struct{ driver.Conn }

func (closing) Connect(context.Context) (driver.Conn, error) { return closing{}, nil }
func (closing) Driver() driver.Driver                        { return nil }
func (closing) Close() error                                 { return errClose }

var errClose = errors.New("the line is cut")

// withPool is GORM's test dialector on such a database, or on none.
type withPool struct {
	tests.DummyDialector
	pool    *sql.DB
	migrate error
}

func (d withPool) Initialize(g *gorm.DB) error {
	if d.pool != nil {
		g.ConnPool = d.pool
	}
	return d.DummyDialector.Initialize(g)
}

func (d withPool) Migrator(*gorm.DB) gorm.Migrator { return migrator{err: d.migrate} }
func (withPool) DataTypeOf(*schema.Field) string   { return "" }

type migrator struct {
	gorm.Migrator
	err error
}

func (m migrator) AutoMigrate(...any) error { return m.err }

func opened(t *testing.T) *sql.DB {
	t.Helper()
	pool := sql.OpenDB(closing{})
	c, err := pool.Conn(t.Context()) // Close only closes what was opened
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	return pool
}

func TestADatabaseWithoutConnections(t *testing.T) {
	if _, err := New(withPool{}, WithPool(1, 1, 0)); !errors.Is(err, gorm.ErrInvalidDB) {
		t.Errorf("a pool without connections: %v", err)
	}
	var log bytes.Buffer
	p, err := New(withPool{}, WithConfig(&gorm.Config{Logger: logger.Discard})) // a logger of the app's own
	if err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	if err := p.Apply(app); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); !errors.Is(err, gorm.ErrInvalidDB) {
		t.Errorf("Close: %v", err)
	}
	if err := p.ready(t.Context()); !errors.Is(err, gorm.ErrInvalidDB) {
		t.Errorf("ready: %v", err)
	}
}

func TestADatabaseThatCannotBeClosed(t *testing.T) {
	p, err := New(withPool{pool: opened(t)})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); !errors.Is(err, errClose) {
		t.Errorf("%v", err)
	}

	// A migration that fails leaves no connections behind.
	pool, failed := opened(t), errors.New("no such type")
	if _, err := New(withPool{pool: pool, migrate: failed}, WithModels(&struct{ ID int }{})); !errors.Is(err, failed) {
		t.Errorf("%v", err)
	}
	if n := pool.Stats().OpenConnections; n != 0 {
		t.Errorf("%d connections stay open", n)
	}
}

func TestOnlyTheTypeScriptIsWritten(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	cfg, pool := typeScriptMode(withPool{}, &gorm.Config{Logger: newSQLLog()})
	if !cfg.DryRun || !cfg.DisableAutomaticPing || cfg.Logger != logger.Discard || pool.maxOpen != 1 {
		t.Errorf("%+v %+v", cfg, pool)
	}
	if _, _ = typeScriptMode(withPool{}, cfg); strings.Count(log.String(), "no connection") != 1 {
		t.Errorf("%s", log.String())
	}
}

func TestWhichStatementsAreLogged(t *testing.T) {
	failed := errors.New("no")
	for _, c := range []struct {
		level logger.LogLevel
		took  time.Duration
		err   error
		want  string
	}{
		{logger.Silent, time.Hour, failed, ""},
		{logger.Error, 0, failed, "a statement failed"},
		{logger.Error, 0, logger.ErrRecordNotFound, ""},
		{logger.Error, time.Hour, nil, ""},
		{logger.Warn, time.Hour, nil, "a statement was slow"},
		{logger.Warn, 0, nil, ""},
		{logger.Info, 0, nil, "aemeath/db: statement"},
	} {
		var log bytes.Buffer
		l := newSQLLog().LogMode(c.level).(*sqlLog)
		app := aemeath.New()
		app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
		l.app.Store(app)
		l.Trace(t.Context(), time.Now().Add(-c.took), func() (string, int64) { return "SELECT 1", 1 }, c.err)
		if got := log.String(); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", fmt.Sprint(c), got)
		}
	}
}
