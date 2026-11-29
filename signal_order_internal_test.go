package aemeath

import (
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// SIGINT and SIGTERM must be caught before the server starts. They were
// caught only after the server had been started in its goroutine, so a stop
// signal arriving in between (a CI runner sending it as soon as the server
// answered, Kubernetes stopping a pod that just started) killed the process:
// no graceful shutdown, no shutdown hooks. It happened on CI on macOS.
func TestStopSignalsAreCaughtBeforeTheServerStarts(t *testing.T) {
	old := notifySignals
	t.Cleanup(func() { notifySignals = old })
	var caught atomic.Bool
	notifySignals = func(c chan<- os.Signal, sig ...os.Signal) {
		time.Sleep(100 * time.Millisecond) // a slow moment in between, as on a busy machine
		old(c, sig...)
		caught.Store(true)
	}

	a := New()
	srv := &http.Server{}
	started := make(chan bool, 1)
	stop := make(chan struct{})
	err := a.run(srv, func() error {
		started <- caught.Load()
		close(stop)
		return http.ErrServerClosed
	})
	<-stop
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
	if !<-started {
		t.Error("the server started before SIGINT and SIGTERM were caught")
	}
}
