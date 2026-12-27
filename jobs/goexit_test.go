package jobs_test

import (
	"context"
	"io"
	"log/slog"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

// runtime.Goexit in a job ended the worker for good: with as many such jobs as
// workers, nothing ran any more, and nothing said so.
func TestGoexitDoesNotCostAWorker(t *testing.T) {
	r := jobs.New(jobs.WithWorkers(2), jobs.WithRetries(1), jobs.WithBackoff(func(int) time.Duration { return 0 }),
		jobs.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	r.Start()
	for range 5 {
		if err := r.Enqueue(jobs.Func(func(context.Context) error { runtime.Goexit(); return nil })); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, "the jobs to be given up on", func() bool { return r.Stats().Failed == 5 })
	if s := r.Stats(); s.Retried != 5 || s.Succeeded != 0 {
		t.Errorf("%+v, want each retried once and none succeeded", s)
	}
	// Both workers are back.
	var together atomic.Int32
	for range 2 {
		if err := r.Enqueue(jobs.Func(func(ctx context.Context) error {
			together.Add(1)
			for together.Load() < 2 && ctx.Err() == nil {
				time.Sleep(time.Millisecond)
			}
			return nil
		})); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, "two jobs at the same time", func() bool { return r.Stats().Succeeded == 2 })
	if err := r.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}
