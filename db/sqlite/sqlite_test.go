package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/internal/dbtest"
	"github.com/naufalraism/aemeath/db/sqlite"
)

type Task struct {
	ID    uint   `gorm:"primaryKey" json:"id"`
	Title string `json:"title"`
}

type newTask struct {
	Title string `json:"title" validate:"required"`
}

func newApp(t *testing.T) (*aemeath.App, *db.Plugin) {
	t.Helper()
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"), db.WithModels(&Task{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() }) // Windows cannot delete an open database file
	app := aemeath.New()
	app.EnableHealth()
	if err := app.RegisterPlugin(p); err != nil {
		t.Fatal(err)
	}
	aemeath.POST(app, "/tasks", func(c *aemeath.Ctx, in newTask) (Task, error) {
		task := Task{Title: in.Title}
		if err := db.From(c).Create(&task).Error; err != nil {
			return Task{}, err
		}
		return task, nil
	}, aemeath.Status(201))
	aemeath.GET(app, "/tasks", func(c *aemeath.Ctx, _ struct{}) ([]Task, error) {
		tasks := []Task{}
		return tasks, db.From(c).Find(&tasks).Error
	})
	return app, p
}

func call(app http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestOpenMigratesAndHandlersUseTheDatabase(t *testing.T) {
	app, _ := newApp(t)

	rec := call(app, "POST", "/tasks", `{"title":"write tests"}`)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"id":1`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	call(app, "POST", "/tasks", `{"title":"ship it"}`)

	rec = call(app, "GET", "/tasks", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "write tests") || !strings.Contains(rec.Body.String(), "ship it") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec = call(app, "POST", "/tasks", `{}`); rec.Code != 422 {
		t.Fatalf("validation still applies in front of the database: %d", rec.Code)
	}
}

func TestDataSurvivesReopeningTheDatabaseFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "keep.db")
	first, err := sqlite.Open(file, db.WithModels(&Task{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	if err := first.DB.Create(&Task{Title: "persisted"}).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := first.DB.DB()
	_ = sqlDB.Close()

	second, err := sqlite.Open(file, db.WithModels(&Task{})) // migrating again must not lose rows
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	var got Task
	if err := second.DB.First(&got).Error; err != nil || got.Title != "persisted" {
		t.Fatalf("got %+v, err = %v", got, err)
	}
}

func TestReadinessReflectsTheDatabase(t *testing.T) {
	app, p := newApp(t)
	if rec := call(app, "GET", "/readyz", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"database":"ok"`) {
		t.Fatalf("readyz = %d %s", rec.Code, rec.Body)
	}
	var sqlDB *sql.DB
	sqlDB, err := p.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()
	rec := call(app, "GET", "/readyz", "")
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"database":"failed"`) {
		t.Fatalf("readyz with a closed database = %d %s", rec.Code, rec.Body)
	}
	if call(app, "GET", "/healthz", "").Code != 200 {
		t.Fatal("liveness must not depend on the database")
	}
}

func TestOpenReportsAnUnusableLocation(t *testing.T) {
	_, err := sqlite.Open(filepath.Join(t.TempDir(), "missing", "dir", "x.db"))
	if err == nil || !strings.Contains(err.Error(), "aemeath/db") {
		t.Fatalf("err = %v, want an aemeath/db error", err)
	}
}

func TestCloseIsIdempotentAndRunsAtShutdown(t *testing.T) {
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("a second Close must be harmless: %v", err)
	}
	if err := p.DB.Exec("select 1").Error; err == nil {
		t.Fatal("the database is still usable after Close")
	}
}

func TestSQLiteSharedSuite(t *testing.T) {
	dbtest.Run(t, func(t *testing.T) *db.Plugin {
		p, err := sqlite.Open(filepath.Join(t.TempDir(), "suite.db"))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}, dbtest.Options{Concurrent: false})
}

// A missing row is an ordinary 404 and must not fill the log with red GORM errors.
func TestMissingRowsAreNotLoggedByGORM(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = f // the default logger writes where stderr pointed when the plugin was created
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "log.db"), db.WithModels(&Task{}))
	os.Stderr = old
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(); _ = f.Close() })

	var task Task
	if err := p.DB.First(&task, 12345).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("want ErrRecordNotFound, got %v", err)
	}
	// A real SQL error must still be logged: the logger is quiet, not disabled.
	_ = p.DB.Exec("SELECT * FROM no_such_table").Error
	logged, _ := os.ReadFile(f.Name())
	if strings.Contains(string(logged), "record not found") {
		t.Fatalf("a missing row was logged:\n%s", logged)
	}
	if !strings.Contains(string(logged), "no_such_table") {
		t.Fatalf("real errors must still be logged, got:\n%s", logged)
	}
}

// db.WithConfig replaces the GORM configuration. A configuration without a
// Logger must still log SQL without its values: with GORM's own logger, a
// failed sign-up wrote the e-mail address into the log again, as before
// v0.18.0. A Logger the app sets itself is kept, and the app's configuration
// is not changed.
func TestWithConfigKeepsValuesOutOfTheSQLLog(t *testing.T) {
	cfg := &gorm.Config{TranslateError: true}
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "cfg.db"), db.WithConfig(cfg))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })

	// GORM asks its logger to filter the values of a statement before it
	// writes the SQL; without a filter they are written into the SQL.
	f, ok := p.DB.Logger.(gorm.ParamsFilter)
	if !ok {
		t.Fatal("with WithConfig the logger does not filter values: a failed INSERT logs VALUES ('ana@example.com')")
	}
	if _, params := f.ParamsFilter(context.Background(), "INSERT INTO accounts (email) VALUES (?)", "ana@example.com"); len(params) != 0 {
		t.Fatalf("with WithConfig the logger keeps the values %v", params)
	}
	if cfg.Logger != nil {
		t.Error("WithConfig changed the configuration the app passed in")
	}

	own := logger.Discard
	p2, err := sqlite.Open(filepath.Join(t.TempDir(), "own.db"), db.WithConfig(&gorm.Config{Logger: own}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p2.Close() })
	if p2.DB.Logger != own {
		t.Error("a Logger the app set itself was replaced")
	}
}
