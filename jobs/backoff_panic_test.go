package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

// A list of waits shorter than the retries is an easy mistake. It ended the
// whole process, server included.
func TestBackoffThatPanics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log strings.Builder
		waits := []time.Duration{time.Second}
		r := jobs.New(jobs.WithRetries(2), jobs.WithLogger(slog.New(slog.NewTextHandler(&log, nil))),
			jobs.WithBackoff(func(attempt int) time.Duration { return waits[attempt-1] }))
		r.Start()
		runs, last := 0, time.Now()
		var waited time.Duration
		if err := r.Enqueue(jobs.Func(func(context.Context) error {
			runs++
			waited, last = time.Since(last), time.Now()
			return errors.New("no")
		})); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if s := r.Stats(); runs != 3 || s.Failed != 1 || s.Retried != 2 {
			t.Errorf("%d runs, %+v", runs, s)
		}
		if waited < 500*time.Millisecond || waited > 10*time.Second || !strings.Contains(log.String(), "the WithBackoff function panicked") {
			t.Errorf("waited %v; log: %s", waited, log.String())
		}
		if err := r.Shutdown(t.Context()); err != nil {
			t.Error(err)
		}
	})
}
