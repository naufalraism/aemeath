package jobs_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

type failsUntil struct{ left int }

func (f *failsUntil) Run(context.Context) error {
	if f.left--; f.left >= 0 {
		return errors.New("not yet")
	}
	return nil
}

// WithRetries(math.MaxInt) means to try for ever. One more than that is
// negative, so the job was given up after its first attempt.
func TestEveryNumberOfRetries(t *testing.T) {
	for _, c := range []struct{ retries, fails, retried, failed int }{
		{0, 1, 0, 1}, {1, 1, 1, 0}, {1, 2, 1, 1}, {2, 5, 2, 1}, {math.MaxInt, 50, 50, 0}, {math.MaxInt - 1, 50, 50, 0},
	} {
		synctest.Test(t, func(t *testing.T) {
			r := jobs.New(jobs.WithRetries(c.retries), jobs.WithBackoff(func(int) time.Duration { return time.Minute }), jobs.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
			r.Start()
			if err := r.Enqueue(&failsUntil{c.fails}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Hour)
			if s := r.Stats(); s.Retried != int64(c.retried) || s.Failed != int64(c.failed) || s.Succeeded != int64(1-c.failed) {
				t.Errorf("%+v: %+v", c, s)
			}
			if err := r.Shutdown(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
}
