// Package jobs runs background work inside the application process: a bounded
// queue, a pool of workers, retries with backoff, and periodic jobs.
//
// It is meant for fire-and-forget work such as sending an email or resizing an
// image. The queue lives in memory, so queued jobs are lost if the process
// crashes: use a durable queue when a job must never be lost.
//
//	runner := jobs.New(jobs.WithWorkers(4))
//	app.RegisterPlugin(runner)                       // starts the workers, stops them on shutdown
//
//	// in a handler:
//	err := jobs.From(c).Enqueue(&SendWelcomeEmail{To: user.Email})
//
//	// somewhere at startup:
//	runner.Every(time.Hour, &CleanupExpiredSessions{})
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/naufalraism/aemeath"
)

// Job is a unit of background work. ctx is cancelled when the runner is forced
// to stop, so long jobs should return when it is done.
type Job interface {
	Run(ctx context.Context) error
}

// Timeouter is implemented by a job that needs its own time limit per
// attempt, overriding WithJobTimeout. Return 0 for no limit, or a negative
// value to use the runner's limit.
type Timeouter interface {
	Timeout() time.Duration
}

// Func adapts a function to a Job.
type Func func(ctx context.Context) error

// Run implements Job.
func (f Func) Run(ctx context.Context) error { return f(ctx) }

var (
	// ErrQueueFull is returned by Enqueue when the queue has no room left. A
	// job that waits for its next attempt takes room too.
	ErrQueueFull = errors.New("jobs: the queue is full")
	// ErrClosed is returned after Shutdown.
	ErrClosed = errors.New("jobs: the runner is shut down")
)

// Stats are counters since the runner was created.
type Stats struct {
	Enqueued  int64 // accepted by Enqueue (and by Every ticks)
	Succeeded int64
	Failed    int64 // gave up after the last attempt, or dropped at shutdown
	Retried   int64 // attempts after the first
	Queued    int   // waiting right now, for a worker or for their next attempt
}

// Option configures a Runner.
type Option func(*Runner)

// WithWorkers sets how many jobs run at the same time (default 4).
func WithWorkers(n int) Option { return func(r *Runner) { r.workers = n } }

// WithQueueSize sets how many jobs can wait, for a worker or for their next
// attempt (default 256).
func WithQueueSize(n int) Option { return func(r *Runner) { r.queueSize = n } }

// WithRetries sets how many extra attempts a failing job gets (default 2, so 3 attempts in total).
func WithRetries(n int) Option { return func(r *Runner) { r.retries = n } }

// WithBackoff sets the wait before retry number attempt (1 for the first retry).
func WithBackoff(fn func(attempt int) time.Duration) Option {
	return func(r *Runner) { r.backoff = fn }
}

// WithJobTimeout limits each attempt of a job to d (default: no limit). When
// the time is up the job's context is cancelled and the attempt counts as
// failed, so it is retried like any other error. Go cannot stop a goroutine
// from outside: a job must watch ctx (pass it to database and HTTP calls) for
// the limit to free its worker. A job can set its own limit by implementing
// Timeouter.
func WithJobTimeout(d time.Duration) Option { return func(r *Runner) { r.jobTimeout = d } }

// WithLogger sets the logger (default slog.Default()).
func WithLogger(l *slog.Logger) Option { return func(r *Runner) { r.logger = l } }

// Exponential waits base, 2*base, 4*base, ... up to one minute. A base of
// 0 (or less) retries at once.
func Exponential(base time.Duration) func(attempt int) time.Duration {
	return func(attempt int) time.Duration {
		if base <= 0 {
			return 0
		}
		if attempt < 1 {
			attempt = 1
		}
		if attempt > 20 {
			return time.Minute
		}
		d := base << (attempt - 1)
		if d <= 0 || d > time.Minute { // d <= 0: the doubling overflowed
			return time.Minute
		}
		return d
	}
}

type task struct {
	job     Job
	attempt int    // 1 for the first try
	done    func() // called once, when the job has succeeded, failed for good or been dropped
}

func (t *task) finish() {
	if t.done != nil {
		t.done()
	}
}

// Runner is a queue with a pool of workers. Use New.
type Runner struct {
	workers    int
	queueSize  int
	retries    int
	jobTimeout time.Duration
	backoff    func(attempt int) time.Duration
	logger     *slog.Logger

	queue   chan *task
	baseCtx context.Context
	cancel  context.CancelFunc
	stopCh  chan struct{} // closed by Shutdown: stops tickers and aborts retries that are waiting

	mu           sync.RWMutex // guards closed, and sends on queue
	closed       bool
	startOnce    sync.Once
	shutdownOnce sync.Once
	workersWG    sync.WaitGroup
	tickersWG    sync.WaitGroup
	retryWG      sync.WaitGroup // jobs waiting for their next attempt

	// waiting counts the jobs that hold room: those in queue, and those that
	// wait for their next attempt.
	waiting atomic.Int64

	enqueued, succeeded, failed, retried atomic.Int64
}

// New creates a Runner. Call Start (or register it as a plugin) to run jobs.
func New(opts ...Option) *Runner {
	r := &Runner{workers: 4, queueSize: 256, retries: 2, backoff: Exponential(time.Second)}
	for _, o := range opts {
		o(r)
	}
	if r.workers < 1 || r.queueSize < 1 || r.retries < 0 || r.backoff == nil || r.jobTimeout < 0 {
		panic("aemeath/jobs: WithWorkers and WithQueueSize need a value of at least 1, WithRetries and WithJobTimeout cannot be negative, and WithBackoff cannot be nil")
	}
	if r.logger == nil {
		r.logger = slog.Default()
	}
	// Every worker may still send back a job that failed while the queue is
	// full: with room for those, a retry never blocks.
	r.queue = make(chan *task, r.queueSize+r.workers)
	r.stopCh = make(chan struct{})
	r.baseCtx, r.cancel = context.WithCancel(context.Background())
	return r
}

// Start launches the workers. It is safe to call more than once.
func (r *Runner) Start() {
	r.startOnce.Do(func() {
		for i := 0; i < r.workers; i++ {
			r.workersWG.Add(1)
			go r.worker()
		}
	})
}

// Enqueue adds a job without blocking. It returns ErrQueueFull when there is
// no room, and ErrClosed after Shutdown.
func (r *Runner) Enqueue(j Job) error {
	if j == nil {
		return errors.New("jobs: cannot enqueue a nil job")
	}
	return r.enqueue(&task{job: j, attempt: 1})
}

func (r *Runner) enqueue(t *task) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return ErrClosed
	}
	for {
		n := r.waiting.Load()
		if n >= int64(r.queueSize) {
			return ErrQueueFull
		}
		if r.waiting.CompareAndSwap(n, n+1) {
			break
		}
	}
	r.enqueued.Add(1)
	r.queue <- t // has room: see waiting
	return nil
}

// Every enqueues j once per interval, starting one interval from now. If the
// previous run has not finished when the next tick arrives (it is still
// running, or waiting for a retry), that tick is skipped.
func (r *Runner) Every(interval time.Duration, j Job) error {
	if interval <= 0 || j == nil {
		panic("aemeath/jobs: Every needs a positive interval and a job")
	}
	r.mu.RLock()
	if r.closed {
		r.mu.RUnlock()
		return ErrClosed
	}
	r.tickersWG.Add(1)
	r.mu.RUnlock()

	busy := new(atomic.Bool)
	go func() {
		defer r.tickersWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if !busy.CompareAndSwap(false, true) {
					continue
				}
				if err := r.enqueue(&task{job: j, attempt: 1, done: func() { busy.Store(false) }}); err != nil {
					busy.Store(false)
					r.logger.Warn("periodic job skipped", "job", fmt.Sprintf("%T", j), "error", err)
				}
			case <-r.stopCh:
				return
			}
		}
	}()
	return nil
}

func (r *Runner) worker() {
	defer r.workersWG.Done()
	var running *task
	defer func() {
		if running == nil {
			return // the queue is closed
		}
		// The job called runtime.Goexit, as t.FailNow of a test helper does. It
		// ends this goroutine whatever we do, and the worker with it: the
		// attempt failed, and another worker takes its place.
		r.settle(running, errGoexit)
		r.workersWG.Add(1)
		go r.worker()
	}()
	for t := range r.queue {
		r.waiting.Add(-1)
		running = t
		err := r.runSafely(t.job)
		running = nil
		r.settle(t, err)
	}
}

var errGoexit = errors.New("the job called runtime.Goexit")

// settle records how an attempt ended. A failed one with retries left is
// scheduled again after its backoff without keeping the worker: the worker
// takes the next job meanwhile.
func (r *Runner) settle(t *task, err error) {
	name := fmt.Sprintf("%T", t.job)
	if err == nil {
		r.succeeded.Add(1)
		t.finish()
		return
	}
	if t.attempt > r.retries { // not retries+1, which overflows for math.MaxInt
		r.failed.Add(1)
		r.logger.Error("job failed", failure(name, err, "attempts", t.attempt)...)
		t.finish()
		return
	}
	drop := func() {
		r.waiting.Add(-1)
		r.failed.Add(1)
		r.logger.Error("job dropped at shutdown while waiting to retry", failure(name, err, "attempts", t.attempt)...)
		t.finish()
	}
	delay := r.delay(t.attempt)
	// Without this, jobs that keep failing, such as emails while the mail
	// server is down, piled up outside the limit of the queue.
	r.waiting.Add(1)

	r.mu.RLock()
	if r.closed { // Shutdown has begun: it no longer waits for new retries
		r.mu.RUnlock()
		drop()
		return
	}
	r.retryWG.Add(1)
	r.mu.RUnlock()
	r.logger.Warn("job failed, will retry", failure(name, err, "attempt", t.attempt, "retry_in", delay)...)

	go func() {
		defer r.retryWG.Done()
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.stopCh:
			drop()
			return
		}
		t.attempt++
		select {
		case r.queue <- t: // Shutdown closes the queue only after retryWG is done
			r.retried.Add(1)
		case <-r.stopCh:
			drop()
		}
	}()
}

// delay is the wait before the retry after attempt. The function of
// WithBackoff is the app's: one that panics, such as a list of waits shorter
// than the retries, took the whole server down.
func (r *Runner) delay(attempt int) (d time.Duration) {
	defer func() {
		if p := recover(); p != nil {
			d = Exponential(time.Second)(attempt)
			r.logger.Error("the WithBackoff function panicked; waiting as without it", "attempt", attempt, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
		}
	}()
	return r.backoff(attempt)
}

// timeoutFor returns the time limit of one attempt of j (0: none).
func (r *Runner) timeoutFor(j Job) time.Duration {
	if t, ok := j.(Timeouter); ok {
		if d := t.Timeout(); d >= 0 {
			return d
		}
	}
	return r.jobTimeout
}

// panicError is the error of an attempt that panicked. Its stack, which says
// where, goes into the log.
type panicError struct {
	value any
	stack []byte
}

func (e *panicError) Error() string { return fmt.Sprintf("panic: %v", e.value) }

// failure returns the log attributes of a failed attempt.
func failure(name string, err error, more ...any) []any {
	attrs := append([]any{"job", name}, more...)
	attrs = append(attrs, "error", err)
	if p := (*panicError)(nil); errors.As(err, &p) {
		attrs = append(attrs, "stack", string(p.stack))
	}
	return attrs
}

// runSafely turns a panic into an error so one bad job cannot kill a worker,
// and applies the attempt's time limit.
func (r *Runner) runSafely(j Job) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = &panicError{p, debug.Stack()}
		}
	}()
	ctx := r.baseCtx
	if d := r.timeoutFor(j); d > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
		defer func() {
			// A job that still finished counts as a success; one that gave up
			// because of the limit gets an error that says so.
			if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) && r.baseCtx.Err() == nil {
				err = fmt.Errorf("timed out after %v: %w", d, err)
			}
		}()
	}
	return j.Run(ctx)
}

// Shutdown stops accepting jobs and periodic ticks, lets the running and
// already queued jobs finish, and returns when they have, or when ctx ends. If
// ctx ends first, the jobs' context is cancelled and ctx.Err() is returned
// without waiting for jobs that ignore it. A job that is waiting to retry is dropped.
//
// Jobs that were queued before Start are dropped if Start was never called.
func (r *Runner) Shutdown(ctx context.Context) error {
	r.shutdownOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		close(r.stopCh)
		r.mu.Unlock()

		r.tickersWG.Wait()
		r.retryWG.Wait() // waiting retries see stopCh and are dropped

		r.mu.Lock()
		close(r.queue) // nobody can send any more: Enqueue sees closed first
		r.mu.Unlock()
	})

	done := make(chan struct{})
	go func() {
		r.workersWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		r.cancel()
		return nil
	case <-ctx.Done():
		r.cancel()
		return ctx.Err()
	}
}

// Stats returns the counters.
func (r *Runner) Stats() Stats {
	return Stats{
		Enqueued:  r.enqueued.Load(),
		Succeeded: r.succeeded.Load(),
		Failed:    r.failed.Load(),
		Retried:   r.retried.Load(),
		Queued:    int(r.waiting.Load()), // what Enqueue looks at
	}
}

// Apply provides the runner to handlers, starts the workers, and stops them
// when the server shuts down.
func (r *Runner) Apply(app *aemeath.App) error {
	aemeath.Provide(app, r)
	app.OnShutdown(r.Shutdown)
	r.Start()
	return nil
}

// From returns the runner of the application handling c.
func From(c *aemeath.Ctx) *Runner { return aemeath.MustGet[*Runner](c) }
