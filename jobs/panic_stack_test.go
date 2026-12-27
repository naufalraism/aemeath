package jobs_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

type brokenJob struct{ counts map[string]int }

func (j *brokenJob) Run(context.Context) error { j.counts["x"]++; return nil }

// "panic: assignment to entry in nil map" alone does not say where.
func TestAPanicIsLoggedWithItsStack(t *testing.T) {
	var out bytes.Buffer
	r := jobs.New(jobs.WithWorkers(1), jobs.WithRetries(1), jobs.WithJobTimeout(time.Minute),
		jobs.WithBackoff(func(int) time.Duration { return 0 }), jobs.WithLogger(slog.New(slog.NewTextHandler(&out, nil))))
	r.Start()
	if err := r.Enqueue(&brokenJob{}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the job to be given up on", func() bool { return r.Stats().Failed == 1 })
	if err := r.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d lines, want one per attempt:\n%s", len(lines), &out)
	}
	for _, line := range lines {
		if !strings.Contains(line, "nil map") || !strings.Contains(line, "brokenJob).Run") || !strings.Contains(line, "panic_stack_test.go") {
			t.Errorf("the line does not say where the job panicked: %s", line)
		}
	}
}
