package jobs_test

import (
	"context"
	"testing"

	"github.com/naufalraism/aemeath/jobs"
)

// When Stats says that nothing is queued, there is room: a caller that waited
// for it is not told that the queue is full.
func TestAnEmptyQueueHasRoom(t *testing.T) {
	r := jobs.New(jobs.WithWorkers(1), jobs.WithQueueSize(1))
	r.Start()
	defer func() { _ = r.Shutdown(context.Background()) }()
	job := jobs.Func(func(context.Context) error { return nil })
	for i := range 200000 {
		for r.Stats().Queued > 0 { //nolint:revive // busy on purpose: the gap is short
		}
		if err := r.Enqueue(job); err != nil {
			t.Fatalf("job %d: nothing is queued, and %v", i, err)
		}
	}
}
