package jobs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// safeLog is a buffer the runner and the test may use at once.
type safeLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *safeLog) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *safeLog) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func logged(opts ...Option) (*Runner, *safeLog) {
	l := &safeLog{}
	return New(append(opts, WithLogger(slog.New(slog.NewTextHandler(l, nil))))...), l
}

func soon(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("%s: not in 5 seconds", what)
}

// A periodic job that fails for good runs again at the next tick.
func TestAPeriodicJobThatAlwaysFails(t *testing.T) {
	r, _ := logged(WithRetries(0))
	r.Start()
	var runs atomic.Int32
	if err := r.Every(time.Millisecond, Func(func(context.Context) error { runs.Add(1); return errors.New("no") })); err != nil {
		t.Fatal(err)
	}
	soon(t, "a second run", func() bool { return runs.Load() > 2 })
	if err := r.Shutdown(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestAPeriodicJobWithoutRoomIsLogged(t *testing.T) {
	r, log := logged(WithQueueSize(1)) // no workers yet
	nothing := Func(func(context.Context) error { return nil })
	_ = r.Enqueue(nothing)
	if err := r.Every(time.Millisecond, nothing); err != nil {
		t.Fatal(err)
	}
	soon(t, "a line in the log", func() bool { return strings.Contains(log.String(), "periodic job skipped") })
	r.Start()
	soon(t, "a run once there is room", func() bool { return r.Stats().Succeeded > 2 })
	for range 2 {
		if err := r.Shutdown(t.Context()); err != nil {
			t.Error(err)
		}
		if err := r.Every(time.Hour, nothing); !errors.Is(err, ErrClosed) {
			t.Errorf("%v", err)
		}
	}
	locked := make(chan struct{})
	go func() { r.mu.Lock(); r.mu.Unlock(); close(locked) }() //nolint:staticcheck // only whether it can be had
	select {
	case <-locked:
	case <-time.After(5 * time.Second):
		t.Error("Every after Shutdown kept the lock")
	}
}

type limited time.Duration

func (limited) Run(context.Context) error { return nil }
func (l limited) Timeout() time.Duration  { return time.Duration(l) }

func TestTheTimeLimitOfAJob(t *testing.T) {
	r, log := logged(WithJobTimeout(time.Minute), WithRetries(0))
	for d, want := range map[time.Duration]time.Duration{-1: time.Minute, 0: 0, 1: 1, time.Hour: time.Hour} {
		if got := r.timeoutFor(limited(d)); got != want {
			t.Errorf("%v: %v, want %v", d, got, want)
		}
	}
	r.jobTimeout = 20 * time.Millisecond
	if err := r.runSafely(Func(func(ctx context.Context) error { <-ctx.Done(); return nil })); err != nil {
		t.Errorf("a job that finished late did finish: %v", err)
	}
	if err := r.runSafely(Func(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })); err == nil || !strings.HasPrefix(err.Error(), "timed out after 20ms: ") {
		t.Errorf("a job that gave up: %v", err)
	}
	if err := r.runSafely(Func(func(context.Context) error { return errors.New("no") })); err == nil || err.Error() != "no" {
		t.Errorf("a job that failed: %v", err)
	}
	if log.String() != "" {
		t.Errorf("%s", log)
	}
}

func TestTheWaitsOfExponential(t *testing.T) {
	wait := Exponential(time.Second)
	for attempt, want := range map[int]time.Duration{-1: time.Second, 0: time.Second, 1: time.Second, 2: 2 * time.Second, 6: 32 * time.Second, 7: time.Minute, 20: time.Minute, 21: time.Minute, math.MaxInt: time.Minute} {
		if got := wait(attempt); got != want {
			t.Errorf("%d: %v, want %v", attempt, got, want)
		}
	}
	if got := Exponential(1 << 50)(15); got != time.Minute { // the doubling overflows
		t.Errorf("%v", got)
	}
	if got := Exponential(time.Minute)(1); got != time.Minute {
		t.Errorf("%v", got)
	}
}
