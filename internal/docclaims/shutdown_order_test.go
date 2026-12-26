package docclaims

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db/sqlite"
	"github.com/naufalraism/aemeath/jobs"
)

// docs/guide/deploy.md, "Graceful shutdown": a job that is finishing still has
// the database, also when the runner was registered before it ("aemeath
// generate job", then "generate api --db"). The hooks ran in reverse order
// only, so the database closed first and the job failed.
func TestDocsJobsFinishBeforeTheDatabaseCloses(t *testing.T) {
	for _, jobsFirst := range []bool{true, false} {
		database, err := sqlite.Open(filepath.Join(t.TempDir(), "app.db"))
		if err != nil {
			t.Fatal(err)
		}
		runner := jobs.New()
		plugins := []aemeath.Plugin{database, runner}
		if jobsFirst {
			plugins = []aemeath.Plugin{runner, database}
		}
		app := aemeath.New()
		for _, p := range plugins {
			if err := app.RegisterPlugin(p); err != nil {
				t.Fatal(err)
			}
		}
		started, result := make(chan struct{}), errors.New("the job did not finish")
		if err := runner.Enqueue(jobs.Func(func(context.Context) error {
			close(started)
			time.Sleep(100 * time.Millisecond) // the server stops meanwhile
			var one int
			result = database.DB.Raw("SELECT 1").Scan(&one).Error
			return nil
		})); err != nil {
			t.Fatal(err)
		}
		<-started

		srv := app.NewServer("127.0.0.1:0")
		served := make(chan error, 1)
		go func() { served <- app.Serve(srv) }()
		time.Sleep(20 * time.Millisecond)
		_ = srv.Shutdown(context.Background())
		if err := <-served; err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Fatal(err)
		}
		if result != nil {
			t.Errorf("jobs registered first: %v: the job's query: %v", jobsFirst, result)
		}
		if err := database.DB.Exec("SELECT 1").Error; err == nil {
			t.Errorf("jobs registered first: %v: the database is still open", jobsFirst)
		}
	}
}
