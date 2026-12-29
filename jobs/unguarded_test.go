package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

// A periodic job that fails for good is run again at its next time. If it did
// not count as done, it would never run again, and nothing would say so.
func TestAPeriodicJobRunsAgainAfterItFailed(t *testing.T) {
	r := jobs.New(jobs.WithRetries(0), jobs.WithLogger(slog.New(slog.DiscardHandler)))
	r.Start()
	defer func() { _ = r.Shutdown(context.Background()) }()
	var runs atomic.Int32
	if err := r.Every(5*time.Millisecond, jobs.Func(func(context.Context) error {
		if runs.Add(1)%2 == 0 {
			panic("boom")
		}
		return errors.New("no")
	})); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); runs.Load() < 4; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d runs", runs.Load())
		}
	}
}

// Nor may a tick that found the queue full be the last one.
func TestAPeriodicJobRunsAgainAfterAFullQueue(t *testing.T) {
	r := jobs.New(jobs.WithWorkers(1), jobs.WithQueueSize(1), jobs.WithLogger(slog.New(slog.DiscardHandler)))
	release := make(chan struct{})
	block := jobs.Func(func(context.Context) error { <-release; return nil })
	r.Start()
	defer func() { _ = r.Shutdown(context.Background()) }()
	_ = r.Enqueue(block)
	for r.Stats().Queued > 0 {
		time.Sleep(time.Millisecond)
	}
	if err := r.Enqueue(block); err != nil {
		close(release) // or Shutdown waits for the first one
		t.Fatal(err)
	}
	ran := make(chan struct{}, 100)
	_ = r.Every(5*time.Millisecond, jobs.Func(func(context.Context) error { ran <- struct{}{}; return nil }))
	time.Sleep(50 * time.Millisecond) // some ticks find no room
	close(release)
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Error("the periodic job never ran")
	}
}
