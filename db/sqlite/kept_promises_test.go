package sqlite_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm/logger"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/sqlite"
)

// The settings of WithPool reach the pool.
func TestWithPoolIsApplied(t *testing.T) {
	pool := func(o db.Option) *sql.DB {
		p, err := sqlite.Open(filepath.Join(t.TempDir(), "a.db"), o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Close() })
		sqlDB, err := p.DB.DB()
		if err != nil {
			t.Fatal(err)
		}
		return sqlDB
	}
	d := pool(db.WithPool(7, 4, time.Hour))
	var used []*sql.Conn
	for range 6 { // at once, of which four may stay
		c, err := d.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		used = append(used, c)
	}
	for _, c := range used {
		_ = c.Close()
	}
	if st := d.Stats(); st.MaxOpenConnections != 7 || st.Idle != 4 {
		t.Errorf("%d allowed, %d idle; want 7 and 4", st.MaxOpenConnections, st.Idle)
	}
	d = pool(db.WithPool(1, 1, time.Millisecond))
	for end := time.Now().Add(5 * time.Second); d.Stats().MaxLifetimeClosed == 0 && time.Now().Before(end); {
		if err := d.PingContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if d.Stats().MaxLifetimeClosed == 0 {
		t.Error("no connection was closed for its age")
	}
}

// The database is part of /readyz, and closed when the app stops.
func TestReadyzAsksTheDatabase(t *testing.T) {
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	if err := app.RegisterPlugin(p); err != nil {
		t.Fatal(err)
	}
	app.EnableHealth()
	for _, want := range []int{200, 503} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
		if w.Code != want {
			t.Errorf("/readyz: %d %s, want %d", w.Code, w.Body, want)
		}
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	}
}

// How long a statement took and how many rows it met are in the log.
func TestDurationAndRowsOfAStatement(t *testing.T) {
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	var out bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewJSONHandler(&out, nil)))
	if err := app.RegisterPlugin(p); err != nil {
		t.Fatal(err)
	}
	l := p.DB.Logger.LogMode(logger.Info)
	for _, c := range []struct {
		ago  time.Duration
		rows int64
		msg  string
	}{{2 * time.Second, 3, "aemeath/db: a statement was slow"}, {0, 0, "aemeath/db: statement"}, {0, -1, "aemeath/db: statement"}} {
		out.Reset()
		l.Trace(t.Context(), time.Now().Add(-c.ago), func() (string, int64) { return "SELECT 1", c.rows }, nil)
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatal(err, out.String())
		}
		ms, _ := m["duration_ms"].(float64)
		rows, there := m["rows"]
		if m["msg"] != c.msg || ms < float64(c.ago.Milliseconds()) || ms > float64(c.ago.Milliseconds())+900 || there != (c.rows >= 0) || there && rows != float64(c.rows) {
			t.Errorf("%+v: %s", c, out.String())
		}
	}
	out.Reset()
	l.Info(t.Context(), "asked for")
	if !bytes.Contains(out.Bytes(), []byte("asked for")) {
		t.Errorf("Info: %q", out.String())
	}
}
