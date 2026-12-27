package jobs_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

// Jobs that wait for a retry were outside the limit of the queue: with the
// mail server down, a queue of 10 took thousands.
func TestRetriesTakeRoomInTheQueue(t *testing.T) {
	const size, workers = 10, 4
	var down atomic.Bool
	down.Store(true)
	r := jobs.New(jobs.WithQueueSize(size), jobs.WithWorkers(workers), jobs.WithRetries(1000),
		jobs.WithBackoff(func(int) time.Duration { return 20 * time.Millisecond }),
		jobs.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	r.Start()
	var ran atomic.Int64
	job := jobs.Func(func(context.Context) error {
		if down.Load() {
			return errors.New("mail server down")
		}
		ran.Add(1)
		return nil
	})
	taken := int64(0)
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); {
		switch err := r.Enqueue(job); {
		case err == nil:
			taken++
		case !errors.Is(err, jobs.ErrQueueFull):
			t.Fatal(err)
		}
	}
	if taken < size || taken > size+workers {
		t.Errorf("a queue of %d with %d workers took %d failing jobs", size, workers, taken)
	}
	// None is lost, and there is room again.
	down.Store(false)
	waitUntil(t, "the jobs to succeed", func() bool { return ran.Load() == taken })
	for i := range size {
		if err := r.Enqueue(job); err != nil {
			t.Fatalf("job %d after the server is back: %v", i, err)
		}
		waitUntil(t, "the next job", func() bool { return ran.Load() == taken+int64(i)+1 })
	}
	if err := r.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}
