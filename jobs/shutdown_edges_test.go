package jobs_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

type jobFunc func(context.Context) error

func (f jobFunc) Run(ctx context.Context) error { return f(ctx) }

// A job that fails when Shutdown has begun is dropped, counted and not waited
// for, whatever its backoff.
func TestAJobThatFailsDuringShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := jobs.New(jobs.WithWorkers(2), jobs.WithBackoff(func(int) time.Duration { return time.Hour }), jobs.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
		r.Start()
		fail := jobFunc(func(context.Context) error { time.Sleep(time.Minute); return errors.New("no") })
		waiting := jobFunc(func(context.Context) error { return errors.New("no") })
		for _, j := range []jobs.Job{fail, waiting, fail} {
			if err := r.Enqueue(j); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Second)
		start := time.Now()
		if err := r.Shutdown(t.Context()); err != nil {
			t.Error(err)
		}
		if took := time.Since(start); took > 3*time.Minute {
			t.Errorf("waited %v", took)
		}
		if s := r.Stats(); s.Enqueued != 3 || s.Failed != 3 || s.Queued != 0 || s.Retried != 0 || s.Succeeded != 0 {
			t.Errorf("%+v", s)
		}
	})
}

// A job that ignores its context does not hold Shutdown beyond its time.
func TestShutdownDoesNotWaitForEver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := jobs.New(jobs.WithWorkers(1))
		r.Start()
		cancelled := make(chan bool, 1)
		_ = r.Enqueue(jobFunc(func(ctx context.Context) error {
			time.Sleep(time.Hour)
			cancelled <- ctx.Err() != nil
			return nil
		}))
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		synctest.Wait()
		start := time.Now()
		if err := r.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Minute {
			t.Errorf("%v after %v", err, time.Since(start))
		}
		if !<-cancelled {
			t.Error("the job was not told")
		}
	})
}
