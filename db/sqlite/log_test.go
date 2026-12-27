package sqlite_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/sqlite"
)

// Failed statements went to stderr as text of two lines, past the logger of
// the app: they were missing where the other logs are, and broke JSON logs.
func TestStatementsAreLoggedByTheApp(t *testing.T) {
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "a.db"), db.WithModels(&Task{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	app := aemeath.New()
	if err := app.RegisterPlugin(p); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	app.SetLogger(slog.New(slog.NewJSONHandler(&out, nil))) // also after RegisterPlugin

	_ = p.DB.Exec("SELECT nope FROM tasks WHERE title = ?", "ana@example.com").Error
	_ = p.DB.First(&Task{}, 99).Error // a missing row
	_ = p.DB.Find(&[]Task{}).Error    // fine
	p.DB.Debug().Find(&[]Task{})      // asked for
	p.DB.Logger.Trace(t.Context(), time.Now().Add(-time.Second), func() (string, int64) { return "SELECT 1", -1 }, nil)
	p.DB.Logger.Info(t.Context(), "hidden")
	p.DB.Logger.Warn(t.Context(), "careful with %s", "this")
	p.DB.Logger.Error(t.Context(), "broken")

	var got []string
	for line := range strings.Lines(out.String()) {
		var rec struct {
			Level, Msg, SQL, Error, Source string
			Ms                             *float64 `json:"duration_ms"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("not one JSON record a line: %q", line)
		}
		got = append(got, rec.Level+" "+strings.TrimPrefix(rec.Msg, "aemeath/db: ")+" | "+rec.SQL)
		if !strings.Contains(rec.Source, "log_test.go:") {
			t.Errorf("%s: source %q is not the line that asked", rec.Msg, rec.Source)
		}
		if rec.SQL != "" && rec.Ms == nil {
			t.Errorf("%s: no duration", rec.Msg)
		}
	}
	want := []string{
		"ERROR a statement failed | SELECT nope FROM tasks WHERE title = ?",
		"INFO statement | SELECT * FROM `tasks`",
		"WARN a statement was slow | SELECT 1",
		"WARN careful with this | ",
		"ERROR broken | ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("logged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if strings.Contains(out.String(), "ana@example.com") {
		t.Error("a value is in the log")
	}
}
